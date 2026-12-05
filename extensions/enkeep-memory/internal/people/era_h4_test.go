package people

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/norm"
)

// Metric 7 (people half, design §5.7 row ⑦): Focus Roster ranking is recency/epoch
// weighted so a large imported historical corpus cannot crowd the 25 recent live contacts
// out of focus_people_limit=25; pure-history person cards stay readable with a past marker.
// All fixtures are synthetic English.

const h4FocusToday = "2026-12-05"

func h4RecentContact(i int) *entry.Contact {
	id := fmt.Sprintf("person:recent-%02d", i)
	return &entry.Contact{
		Person: id, Name: fmt.Sprintf("Recent Contact %02d", i),
		Ties: map[string]int{TieDM: 12}, Score: 36,
		First: "2026-03-01", Last: "2026-12-01",
	}
}

func h4OldHistoryContact(i int) *entry.Contact {
	id := fmt.Sprintf("person:old-%02d", i)
	return &entry.Contact{
		Person: id, Name: fmt.Sprintf("Old Contact %02d", i),
		Ties:        map[string]int{TieDM: 200},
		HistoryTies: map[string]int{TieDM: 200},
		Score:       600,
		First:       "2023-01-01", Last: "2024-12-15",
	}
}

func TestH4Metric7_FocusRosterKeepsRecentLiveContacts(t *testing.T) {
	list := map[string]*entry.Contact{}
	for i := 0; i < 25; i++ {
		c := h4RecentContact(i)
		list[c.Person] = c
	}
	for i := 0; i < 30; i++ {
		c := h4OldHistoryContact(i)
		list[c.Person] = c
	}

	// Score-level epoch discount and recency tier.
	if got := FocusDealScore(list["person:old-00"]); got != 300 {
		t.Fatalf("old history FocusDealScore = %d, want 300 (weighted 0.5 of 600)", got)
	}
	if got := FocusDealScore(list["person:recent-00"]); got != 36 {
		t.Fatalf("recent FocusDealScore = %d, want 36 (full weight)", got)
	}
	if tier := FocusRecencyTier(list["person:old-00"], h4FocusToday); tier != 2 {
		t.Fatalf("pure-history tier = %d, want 2", tier)
	}
	if tier := FocusRecencyTier(list["person:recent-00"], h4FocusToday); tier != 0 {
		t.Fatalf("recent live tier = %d, want 0", tier)
	}

	roster := FocusRoster(list, DefaultFocusLimit, h4FocusToday)
	if len(roster) != DefaultFocusLimit {
		t.Fatalf("FocusRoster len = %d, want %d", len(roster), DefaultFocusLimit)
	}
	inRoster := map[string]bool{}
	for _, c := range roster {
		inRoster[c.Person] = true
	}
	for i := 0; i < 25; i++ {
		id := fmt.Sprintf("person:recent-%02d", i)
		if !inRoster[id] {
			t.Errorf("recent active contact %s was pushed out of the Top 25", id)
		}
	}
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("person:old-%02d", i)
		if inRoster[id] {
			t.Errorf("large-volume historical contact %s crowded into the Top 25", id)
		}
	}

	// RefreshFocusTiers (the state mutation the weekly pass runs) assigns focus tiers to
	// exactly the same 25 recent contacts.
	tiers := RefreshFocusTiers(list, DefaultFocusLimit, h4FocusToday)
	focus := map[string]bool{}
	for _, c := range tiers {
		if c.PortraitTier == entry.PortraitTierFocus {
			focus[c.Person] = true
		}
	}
	if len(focus) != DefaultFocusLimit {
		t.Fatalf("focus tier count = %d, want %d", len(focus), DefaultFocusLimit)
	}
	for i := 0; i < 25; i++ {
		id := fmt.Sprintf("person:recent-%02d", i)
		if !focus[id] {
			t.Errorf("RefreshFocusTiers did not mark recent contact %s focus", id)
		}
	}
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("person:old-%02d", i)
		if focus[id] {
			t.Errorf("RefreshFocusTiers marked historical contact %s focus", id)
		}
	}
}

// A mixed contact (old corpus plus recent live dealings) stays in the recent tier and is
// ranked on full current weight plus discounted history.
func TestH4FocusRosterMixedContact(t *testing.T) {
	list := map[string]*entry.Contact{
		"person:mixed": {
			Person: "person:mixed", Name: "Mixed Person",
			Ties:        map[string]int{TieDM: 210}, // 200 history days + 10 recent days
			HistoryTies: map[string]int{TieDM: 200},
			Score:       630, First: "2023-01-01", Last: "2026-11-28",
		},
		"person:recent": h4RecentContact(0),
	}
	if tier := FocusRecencyTier(list["person:mixed"], h4FocusToday); tier != 0 {
		t.Fatalf("mixed contact tier = %d, want 0 (recent live evidence)", tier)
	}
	// live score = (210-200)*3 = 30; history weighted = 200*3*0.5 = 300; base 330;
	// Last 2026-11-28 is 7 days before today -> <=30d boost +max(2, 165) = +165 => 495.
	if got := FocusScore(list["person:mixed"], h4FocusToday); got != 495 {
		t.Fatalf("mixed FocusScore = %d, want 495", got)
	}
	roster := FocusRoster(list, DefaultFocusLimit, h4FocusToday)
	if len(roster) != 2 || roster[0].Person != "person:mixed" {
		t.Fatalf("roster = %+v, want mixed first then recent", roster)
	}
}

// ObserveEra attributes historical days to HistoryTies without dropping them from the
// total Ties/Score that cards and the intersection list use.
func TestH4ObserveEraAttributesHistoryTies(t *testing.T) {
	list := map[string]*entry.Contact{}
	units := []Unit{{
		Entity: "chats", Kind: "dm", Source: "openwechat",
		Who:     map[int]string{1: "person:bob"},
		Lines:   []norm.Line{{N: 1, Body: "hello from the old archive"}},
		Members: []string{"bob"}, Names: map[string]string{"person:bob": "Bob"},
	}}
	ObserveEra(list, "2024-05-01", entry.EraHistory, units, nil)
	c := list["person:bob"]
	if c == nil {
		t.Fatal("contact not created")
	}
	if c.Ties[TieDM] != 1 || c.HistoryTies[TieDM] != 1 {
		t.Fatalf("after history observe: Ties=%v HistoryTies=%v", c.Ties, c.HistoryTies)
	}
	if c.Score != Score(c) || c.Score != 3 {
		t.Fatalf("Score = %d, want full weighted total 3", c.Score)
	}
	// The live path adds to total only.
	Observe(list, "2026-11-20", units, nil)
	if c.Ties[TieDM] != 2 || c.HistoryTies[TieDM] != 1 {
		t.Fatalf("after live observe: Ties=%v HistoryTies=%v", c.Ties, c.HistoryTies)
	}
}

// Metric 7 (card half): a pure-history person card is still built with its relationship
// facts and carries card/line/export Historical markers.
func TestH4Metric7_HistoryPersonCardCarriesPastMarker(t *testing.T) {
	person := "person:old-alice"
	histEntry := &entry.Entry{
		ID: "h4-people-card-1", Facet: entry.People, Grain: entry.Action, Origin: entry.Behavior,
		Person: person, Part: entry.PartFact, Type: "role",
		Text:  "Alice led the old platform team at the previous company.",
		First: "2024-02-01", Last: "2024-02-01",
		Evidence: []entry.Evidence{{
			Source: entry.SrcChat, Ref: "chats/alice-old", Day: "2024-02-01",
			Who: person, Role: "other", Quote: "Alice led the platform team back then.", Era: entry.EraHistory,
		}},
	}
	contact := &entry.Contact{
		Person: person, Name: "Alice Old",
		Ties: map[string]int{TieDM: 40}, HistoryTies: map[string]int{TieDM: 40},
		Score: 120, First: "2023-01-01", Last: "2024-02-01",
	}
	in := Input{
		Entries:  map[string]*entry.Entry{histEntry.ID: histEntry},
		Contacts: map[string]*entry.Contact{person: contact},
		Today:    h4FocusToday,
		Names:    func(string) string { return "Alice Old" },
	}
	card := BuildCard(in, person)
	if card == nil {
		t.Fatal("BuildCard returned nil")
	}
	if !card.Historical {
		t.Error("pure-history card must set Card.Historical")
	}
	markedLines, totalLines := 0, 0
	var factText string
	for sec, lines := range card.Parts {
		for _, l := range lines {
			totalLines++
			if l.Historical {
				markedLines++
			}
			if sec == SecFacts && strings.Contains(l.Text, "old platform team") {
				factText = l.Text
			}
		}
	}
	if totalLines == 0 || markedLines == 0 {
		t.Fatalf("card lines total=%d historical=%d, want at least one marked line", totalLines, markedLines)
	}
	if factText == "" {
		t.Error("historical relationship fact must remain readable on the card")
	}

	exp := ExportPersonPortrait(card, "en")
	if !exp.Historical {
		t.Error("PersonPortraitExport must carry the Historical marker through the private dual channel")
	}
	if !slices.Contains(exp.EvidenceIDs, histEntry.ID) {
		t.Errorf("export evidence IDs %v must reference the historical entry", exp.EvidenceIDs)
	}
}

// A card mixing old and recent entries keeps the relationship lines but is not flagged as
// a pure historical card; individual lines still carry their markers.
func TestH4MixedPersonCardNotCardLevelHistorical(t *testing.T) {
	person := "person:mixed-bob"
	old := &entry.Entry{
		ID: "h4-card-mix-old", Facet: entry.People, Grain: entry.Action, Origin: entry.Behavior,
		Person: person, Part: entry.PartFact, Type: "role", Text: "Bob worked at the old studio years ago.",
		Evidence: []entry.Evidence{{Ref: "chats/bob-old", Day: "2023-01-01", Who: person, Quote: "old studio", Era: entry.EraHistory}},
	}
	now := &entry.Entry{
		ID: "h4-card-mix-now", Facet: entry.People, Grain: entry.Action, Origin: entry.Behavior,
		Person: person, Part: entry.PartFact, Type: "role", Text: "Bob now owns the current platform team.",
		Evidence: []entry.Evidence{{Ref: "chats/bob-now", Day: "2026-11-20", Who: person, Quote: "current team", Era: entry.EraCurrent}},
	}
	in := Input{
		Entries: map[string]*entry.Entry{old.ID: old, now.ID: now},
		Contacts: map[string]*entry.Contact{person: {
			Person: person, Name: "Bob Mixed", Ties: map[string]int{TieDM: 10}, Score: 30,
			First: "2023-01-01", Last: "2026-11-20",
		}},
		Today: h4FocusToday, Names: func(string) string { return "Bob Mixed" },
	}
	card := BuildCard(in, person)
	if card == nil {
		t.Fatal("card nil")
	}
	if card.Historical {
		t.Error("mixed card must not be card-level Historical")
	}
	histMarked := false
	for _, lines := range card.Parts {
		for _, l := range lines {
			if strings.Contains(l.Text, "old studio") && l.Historical {
				histMarked = true
			}
			if strings.Contains(l.Text, "current platform") && l.Historical {
				t.Error("current line must not be marked Historical")
			}
		}
	}
	if !histMarked {
		t.Error("the old line on a mixed card must still carry the Historical marker")
	}
}

// P0-4: a legacy/hand-built contact with cached Score>0 but no Ties map must not be
// demoted to the pure-history recency tier 2.
func TestH4P04FocusRecencyTierLegacyScoreOnlyContact(t *testing.T) {
	legacy := &entry.Contact{Person: "person:legacy-score", Name: "Legacy Score", Score: 120, Last: "2026-11-28"}
	if tier := FocusRecencyTier(legacy, h4FocusToday); tier == 2 {
		t.Fatalf("Score>0 Ties==nil contact must not be tier 2 pure-history, got %d", tier)
	}
	if tier := FocusRecencyTier(legacy, h4FocusToday); tier != 0 {
		t.Fatalf("recent legacy score-only contact tier = %d, want 0", tier)
	}
	// A tie-less zero-score contact has no live signal and is tier 2.
	empty := &entry.Contact{Person: "person:empty", Last: "2026-11-28"}
	if tier := FocusRecencyTier(empty, h4FocusToday); tier != 2 {
		t.Fatalf("zero-score tie-less contact tier = %d, want 2", tier)
	}
	// A genuine pure-history contact (HistoryTies covering Ties) stays tier 2 even with a
	// large cached Score.
	old := h4OldHistoryContact(0)
	if tier := FocusRecencyTier(old, h4FocusToday); tier != 2 {
		t.Fatalf("pure-history contact tier = %d, want 2", tier)
	}
	// The legacy score-only contact still ranks via its cached Score in FocusScore.
	if got := FocusScore(legacy, h4FocusToday); got <= 120 {
		t.Fatalf("legacy FocusScore = %d, want cached Score 120 plus recency boost", got)
	}
}
