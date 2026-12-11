# OnPoint

A Discord bot that tracks Pet Simulator 99 clan battles: points, rank, and who is in the clan.

## Language

### Battles

**Battle**:
One week-long clan competition, running Saturday through Friday.

**Score**:
The battle points a player has earned for the clan while a member. A Score is wiped when the player leaves; rejoining starts it again from zero.
_Avoid_: Contribution, points (when meaning one player's total)

### Rotation

**Slot**:
One of the clan's membership places (50 in a full clan). A Slot may have registered Slot Partners who take turns holding it during a Battle; most Slots have none.
_Avoid_: Spot, seat

**Slot Partners**:
The players an officer has registered to the same Slot, identified by an officer-chosen label. A player belongs to at most one Slot's partners.
_Avoid_: Partner (alone), pair, team

**Holder**:
The member currently occupying a Slot.

**Time Held**:
How long the current Holder has held their Slot since joining.

**Cycle**:
One Slot Partner leaving the clan and another partner of the same Slot joining in their place. A leave and join between players who are not partners of the same Slot is not a Cycle.
_Avoid_: Swap, rotate

**Overlapping**:
A Slot with more than one of its partners in the clan at once. It ends when one leaves, which counts as a Cycle.

**Vacant**:
A Slot with registered partners but no Holder: a partner left and no partner of that Slot has joined yet.
_Avoid_: Empty, open

**Cycle Candidate**:
A Holder whose Score is among the clan's lowest N (default 10), from day 3 of a Battle onward, flagged for officers to consider cycling out. Any Holder can be one, with or without partners.
_Avoid_: Weak holder, low scorer

**Roster Sheet**:
The shared spreadsheet listing every Slot, its Holder, Score, Time Held and Cycle Candidate flag, plus the Cycle history for each Battle, including the Score each departing Holder gave up. Slots are managed by officer commands; the sheet only displays them.
_Avoid_: Spreadsheet, tracker
