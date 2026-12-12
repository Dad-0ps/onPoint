package main

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// zeusBull is the API's active Battle, Nov 28 – Dec 4 2026.
func zeusBull() *ActiveBattleData {
	b := &ActiveBattleData{ConfigName: "ZeusBullBattle2026"}
	b.ConfigData.StartTime = time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC).Unix()
	b.ConfigData.FinishTime = time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC).Unix()
	return b
}

func clanWithBattles(order ...string) *ClanData {
	c := &ClanData{Battles: map[string]ClanBattle{}, BattleOrder: order}
	for _, id := range order {
		c.Battles[id] = ClanBattle{BattleID: id}
	}
	return c
}

var duringZeus = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
var afterZeus = time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC) // a Saturday

func TestTheAPIsActiveBattleIsReadWhileItRuns(t *testing.T) {
	clan := clanWithBattles("CozyBattle2026", "ZeusBullBattle2026")
	id, start := ResolveBattle("", zeusBull(), clan, duringZeus)
	if id != "ZeusBullBattle2026" {
		t.Fatalf("battle = %q", id)
	}
	if want := time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC); !start.Equal(want) {
		t.Fatalf("start = %v, want %v", start, want)
	}
}

func TestAFinishedActiveBattleGivesWayToTheClansNewerBattle(t *testing.T) {
	clan := clanWithBattles("CozyBattle2026", "ZeusBullBattle2026", "ChristmasRngBattle2026")
	id, start := ResolveBattle("", zeusBull(), clan, afterZeus)
	if id != "ChristmasRngBattle2026" {
		t.Fatalf("battle = %q", id)
	}
	if want := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC); !start.Equal(want) {
		t.Fatalf("start = %v, want %v", start, want)
	}
}

func TestAFinishedActiveBattleStaysWhenTheClanHasNothingNewer(t *testing.T) {
	clan := clanWithBattles("CozyBattle2026", "ZeusBullBattle2026")
	if id, _ := ResolveBattle("", zeusBull(), clan, afterZeus); id != "ZeusBullBattle2026" {
		t.Fatalf("battle = %q", id)
	}
}

func TestAFinishedActiveBattleStaysWhenTheClanDidNotPlayIt(t *testing.T) {
	// Without the active Battle on the clan, its newest Battle may be older.
	clan := clanWithBattles("HalloweenGamesBattle2026", "CozyBattle2026")
	if id, _ := ResolveBattle("", zeusBull(), clan, afterZeus); id != "ZeusBullBattle2026" {
		t.Fatalf("battle = %q", id)
	}
}

func TestTheOverrideWinsOverTheAPI(t *testing.T) {
	clan := clanWithBattles("ZeusBullBattle2026", "ChristmasRngBattle2026")
	id, start := ResolveBattle("SomeOtherBattle", zeusBull(), clan, duringZeus)
	if id != "SomeOtherBattle" {
		t.Fatalf("battle = %q", id)
	}
	if want := mostRecentSaturday(duringZeus); !start.Equal(want) {
		t.Fatalf("start = %v, want %v", start, want)
	}
}

func TestAnOverrideNamingTheActiveBattleKeepsItsStart(t *testing.T) {
	_, start := ResolveBattle("ZeusBullBattle2026", zeusBull(), nil, duringZeus)
	if want := time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC); !start.Equal(want) {
		t.Fatalf("start = %v, want %v", start, want)
	}
}

func TestNoActiveBattleAndNoOverrideIsUnknown(t *testing.T) {
	clan := clanWithBattles("ZeusBullBattle2026", "ChristmasRngBattle2026")
	if id, _ := ResolveBattle("", nil, clan, afterZeus); id != "" {
		t.Fatalf("battle = %q", id)
	}
}

func TestDecodingAClanKeepsItsBattleOrder(t *testing.T) {
	body := `{"Name":"0FCL","Owner":7,"Battles":{
		"ZeusBullBattle2026":{"BattleID":"ZeusBullBattle2026","Points":5},
		"ChristmasRngBattle2026":{"BattleID":"ChristmasRngBattle2026","Points":9,"PointContributions":[{"UserID":1,"Points":9}]},
		"AngelBattle2026":{"BattleID":"AngelBattle2026"}}}`
	var c ClanData
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err)
	}
	want := []string{"ZeusBullBattle2026", "ChristmasRngBattle2026", "AngelBattle2026"}
	if !reflect.DeepEqual(c.BattleOrder, want) {
		t.Fatalf("order = %v, want %v", c.BattleOrder, want)
	}
	if c.Name != "0FCL" || c.Owner != 7 || c.Battles["ChristmasRngBattle2026"].PointContributions[0].Points != 9 {
		t.Fatalf("decoded clan = %+v", c)
	}
}

func TestDecodingAClanWithoutBattles(t *testing.T) {
	var c ClanData
	if err := json.Unmarshal([]byte(`{"Name":"0FCL","Battles":null}`), &c); err != nil {
		t.Fatal(err)
	}
	if c.Name != "0FCL" || c.Battles != nil || c.BattleOrder != nil {
		t.Fatalf("decoded clan = %+v", c)
	}
}
