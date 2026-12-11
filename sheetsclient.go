package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"

	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

// rosterFirstColumn and rosterLastColumn bound the part of each Battle tab
// the roster is written to. Everything in it is overwritten on each write;
// officers' edits there are never read back.
const (
	rosterFirstColumn = "A"
	rosterLastColumn  = "C"
)

var (
	ErrSheetNotShared   = errors.New("the Roster Sheet isn't shared with OnPoint as an Editor")
	ErrSheetNotFound    = errors.New("no Google Sheet found at that link")
	ErrSheetsAPIOff     = errors.New("the Google Sheets API isn't enabled for OnPoint's Google Cloud project")
	ErrSheetRateLimited = errors.New("Google Sheets is rate limiting OnPoint; it will retry")
)

// SheetsClient writes Roster Sheets through a Google service account. It
// only maps rows to cells; it holds no roster rules.
type SheetsClient struct {
	svc *sheets.Service
	// Email is the service account's address, which officers share their
	// sheets with.
	Email string

	locks sync.Map // sheet ID → *sync.Mutex, so writes to one sheet don't interleave
}

// NewSheetsClient connects with the service account key in credentials:
// either a path to the key's JSON file or the JSON itself.
func NewSheetsClient(ctx context.Context, credentials string) (*SheetsClient, error) {
	key := []byte(strings.TrimSpace(credentials))
	if !strings.HasPrefix(string(key), "{") {
		data, err := os.ReadFile(credentials)
		if err != nil {
			return nil, fmt.Errorf("read service account key: %w", err)
		}
		key = data
	}

	var account struct {
		ClientEmail string `json:"client_email"`
	}
	if err := json.Unmarshal(key, &account); err != nil || account.ClientEmail == "" {
		return nil, errors.New("service account key has no client_email; is it a service account JSON key?")
	}

	svc, err := sheets.NewService(ctx,
		option.WithAuthCredentialsJSON(option.ServiceAccount, key),
		option.WithScopes(sheets.SpreadsheetsScope))
	if err != nil {
		return nil, fmt.Errorf("connect to Google Sheets: %w", err)
	}
	return &SheetsClient{svc: svc, Email: account.ClientEmail}, nil
}

// CheckAccess confirms the service account can edit the sheet, by
// rewriting the sheet's title unchanged.
func (c *SheetsClient) CheckAccess(ctx context.Context, sheetID string) error {
	unlock := c.lock(sheetID)
	defer unlock()

	sheet, err := c.svc.Spreadsheets.Get(sheetID).Fields("properties.title").Context(ctx).Do()
	if err != nil {
		return sheetsError(err)
	}
	_, err = c.svc.Spreadsheets.BatchUpdate(sheetID, &sheets.BatchUpdateSpreadsheetRequest{
		Requests: []*sheets.Request{{UpdateSpreadsheetProperties: &sheets.UpdateSpreadsheetPropertiesRequest{
			Properties: &sheets.SpreadsheetProperties{Title: sheet.Properties.Title},
			Fields:     "title",
		}}},
	}).Context(ctx).Do()
	return sheetsError(err)
}

// WriteRoster replaces the roster on the sheet's tab, creating the tab if
// it doesn't exist yet. The rows are written first and only leftover rows
// below them cleared, so the tab is never blank.
func (c *SheetsClient) WriteRoster(ctx context.Context, sheetID, tab string, rows [][]any) error {
	unlock := c.lock(sheetID)
	defer unlock()

	if err := c.ensureTab(ctx, sheetID, tab); err != nil {
		return err
	}
	_, err := c.svc.Spreadsheets.Values.Update(sheetID, quoteTab(tab)+"!"+rosterFirstColumn+"1", &sheets.ValueRange{Values: rows}).
		ValueInputOption("RAW").Context(ctx).Do()
	if err != nil {
		return sheetsError(err)
	}
	leftover := fmt.Sprintf("%s!%s%d:%s", quoteTab(tab), rosterFirstColumn, len(rows)+1, rosterLastColumn)
	_, err = c.svc.Spreadsheets.Values.Clear(sheetID, leftover, &sheets.ClearValuesRequest{}).Context(ctx).Do()
	return sheetsError(err)
}

// lock serialises writes to one sheet and returns its unlock.
func (c *SheetsClient) lock(sheetID string) func() {
	mu, _ := c.locks.LoadOrStore(sheetID, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

func (c *SheetsClient) ensureTab(ctx context.Context, sheetID, tab string) error {
	sheet, err := c.svc.Spreadsheets.Get(sheetID).Fields("sheets.properties.title").Context(ctx).Do()
	if err != nil {
		return sheetsError(err)
	}
	for _, s := range sheet.Sheets {
		if s.Properties != nil && s.Properties.Title == tab {
			return nil
		}
	}
	_, err = c.svc.Spreadsheets.BatchUpdate(sheetID, &sheets.BatchUpdateSpreadsheetRequest{
		Requests: []*sheets.Request{{AddSheet: &sheets.AddSheetRequest{Properties: &sheets.SheetProperties{Title: tab}}}},
	}).Context(ctx).Do()
	return sheetsError(err)
}

// quoteTab quotes a tab name for use in an A1 range.
func quoteTab(tab string) string {
	return "'" + strings.ReplaceAll(tab, "'", "''") + "'"
}

// sheetsError turns Google's errors into ones officers can act on.
func sheetsError(err error) error {
	var apiErr *googleapi.Error
	if !errors.As(err, &apiErr) {
		return err
	}
	switch {
	case apiErr.Code == http.StatusTooManyRequests:
		return fmt.Errorf("%w: %v", ErrSheetRateLimited, err)
	case apiErr.Code == http.StatusForbidden && apiDisabled(apiErr):
		return fmt.Errorf("%w: %v", ErrSheetsAPIOff, err)
	case apiErr.Code == http.StatusForbidden:
		return fmt.Errorf("%w: %v", ErrSheetNotShared, err)
	case apiErr.Code == http.StatusNotFound:
		return fmt.Errorf("%w: %v", ErrSheetNotFound, err)
	}
	return err
}

// apiDisabled reports a 403 caused by the Sheets API being off for the
// service account's project, rather than by the sheet's sharing.
func apiDisabled(apiErr *googleapi.Error) bool {
	for _, item := range apiErr.Errors {
		if item.Reason == "accessNotConfigured" {
			return true
		}
	}
	return strings.Contains(apiErr.Message, "SERVICE_DISABLED") || strings.Contains(apiErr.Message, "has not been used in project")
}
