// Package people keeps the people the user deals with (⑤′, design 5.7). This file is the intersection list: who
// the user has dealt with. Being on it decides whom a card is made for and whose chit-chat is kept (3.3); what goes
// on a card is everything resolvable to the person, not only the exchanges with the user.
//
// Dealings, counted a day at a time from the units' resolved speakers (internal/speaker), never from names looked
// up in the whole knowledge base:
//   - dm: a day with a direct chat with them;
//   - group: a day both the user and they spoke in one group (or thread), or one @-mentioned the other;
//   - mail: a day of a mail thread both wrote in, or a thread of the user's they wrote in;
//   - meeting: a meeting, event or recording both are in;
//   - commitment: a promise either way (from the entries).
//
// The list is ordered by how much they dealt; it has no cap. The user's own additions and removals are kept over
// whatever the counts say.
package people

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/norm"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/speaker"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/voice"
)

// Tie kinds (entry.Contact.Ties keys).
const (
	TieDM         = "dm"
	TieGroup      = "group"
	TieMail       = "mail"
	TieMeeting    = "meeting"
	TieCommitment = "commitment"
)

// Ties in display order.
var Ties = []string{TieDM, TieGroup, TieMail, TieMeeting, TieCommitment}

// weight of each tie in the score: a direct chat or a promise says more than a day in one group.
var weight = map[string]int{TieDM: 3, TieGroup: 1, TieMail: 2, TieMeeting: 2, TieCommitment: 3}

// Manual choices.
const (
	Added   = "added"
	Removed = "removed"
)

// Focus Roster defaults and bounds (v0.5 §5.2).
const (
	DefaultFocusLimit = 25
	MinFocusLimit     = 5
	MaxFocusLimit     = 100
	FocusRecencyDays  = 60
)

// Unit is what the list needs of one unit of a day.
type Unit struct {
	Entity  string // chats | meetings | events | recordings | docs…
	Source  string
	Kind    string // dm | group | mail | bot | pr | issue
	Mine    bool   // a thread of the user's (mail)
	Who     map[int]string
	Lines   []norm.Line
	Members []string          // kb person ids
	Names   map[string]string // kb person id → display name, for @-mentions by the user
}

// Observe counts one day's dealings into the list. Call it once per day (the caller keeps a cursor): counts are
// days, so a day counted twice would count double. The live daily path is current-era.
func Observe(list map[string]*entry.Contact, day string, us []Unit, owner []string) {
	ObserveEra(list, day, entry.EraCurrent, us, owner)
}

// ObserveEra is Observe with the evidence epoch of the day's units (PR-H4, design §5.7).
// era=entry.EraHistory attributes the day's tie counts to Contact.HistoryTies in addition to
// the total Ties: person cards and the intersection list keep the full relationship value,
// while Focus Roster ranking discounts the imported old corpus. The H3 History Lane executor
// passes the queued (chat, day) era; the real-time daily/speaker path keeps calling Observe.
func ObserveEra(list map[string]*entry.Contact, day, era string, us []Unit, owner []string) {
	for _, u := range us {
		for who, tie := range dealings(u, owner) {
			addEra(list, who, u.Names[speaker.PersonID(who)], u.Source, tie, day, era)
		}
	}
}

// dealings are the people a unit says the user dealt with that day, and how.
func dealings(u Unit, owner []string) map[string]string {
	out := map[string]string{}
	selfSpoke := false
	spoke := map[string]bool{}
	mentioned := map[string]bool{}
	for _, l := range u.Lines {
		who := u.Who[l.N]
		switch {
		case who == entry.WhoSelf:
			selfSpoke = true
			replyTo := ""
			if m := replyMark.FindStringSubmatch(l.Body); m != nil {
				replyTo = strings.TrimSpace(m[1])
			}
			for id, name := range u.Names {
				if name != "" && slices.Contains(u.Members, id) && (mentionsName(l.Body, name) || replyTo == name) {
					mentioned[speaker.PersonRef(id)] = true // the user @-mentioned or replied to them
				}
			}
		case speaker.PersonID(who) != "":
			spoke[who] = true
			if voice.Mentions(l.Body, owner) {
				mentioned[who] = true // they @-mentioned or named the user
			}
		}
	}
	switch {
	case u.Entity == "meetings" || u.Entity == "events":
		for _, id := range u.Members {
			out[speaker.PersonRef(id)] = TieMeeting
		}
		for who := range spoke {
			out[who] = TieMeeting
		}
	case u.Entity == "recordings":
		for who := range spoke { // only lines a minutes entry names them in
			out[who] = TieMeeting
		}
	case u.Entity != "chats":
	case u.Kind == "dm":
		for who := range spoke {
			out[who] = TieDM
		}
		if len(spoke) == 0 && selfSpoke && len(u.Members) == 1 {
			out[speaker.PersonRef(u.Members[0])] = TieDM
		}
	case u.Kind == "mail":
		if selfSpoke || u.Mine {
			for who := range spoke {
				out[who] = TieMail
			}
		}
	case u.Kind == "bot":
	default: // groups, pull requests and issues
		for who := range spoke {
			if selfSpoke {
				out[who] = TieGroup
			}
		}
		for who := range mentioned {
			out[who] = TieGroup
		}
	}
	return out
}

// replyMark is how a reply is written at the start of a message: "（回复 name：quoted…）" (Lark), "(Reply name: …)".
var replyMark = regexp.MustCompile(`^\s*[（(](?:回复|Reply to|Reply)\s+([^：:）)]{1,40})[：:]`)

// mentionsName: the user @-mentions a person ("@name"); a bare name in the user's text is not an exchange.
func mentionsName(body, name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && !voice.Generic(name) && (strings.Contains(body, "@"+name) || strings.Contains(body, "@ "+name))
}

// CanonicalName strips leading "person:"/"people:" prefixes and normalizes surrounding whitespace.
func CanonicalName(name string) string {
	s := strings.TrimSpace(name)
	for {
		lower := strings.ToLower(s)
		stripped := false
		for _, p := range []string{"person:", "people:", "person：", "people："} {
			if strings.HasPrefix(lower, p) {
				if rest := strings.TrimSpace(s[len(p):]); rest != "" {
					s = rest
					stripped = true
				}
				break
			}
		}
		if !stripped {
			break
		}
	}
	return strings.Join(strings.Fields(s), " ")
}

func addEra(list map[string]*entry.Contact, who, name, source, tie, day, era string) {
	c := list[who]
	if c == nil {
		c = &entry.Contact{Person: who, Ties: map[string]int{}, First: day, Last: day}
		list[who] = c
	}
	if c.Ties == nil {
		c.Ties = map[string]int{}
	}
	if clean := CanonicalName(name); clean != "" {
		c.Name = clean
	}
	if c.Source == "" {
		c.Source = sourceOf(who, source)
	}
	c.Ties[tie]++
	if era == entry.EraHistory {
		if c.HistoryTies == nil {
			c.HistoryTies = map[string]int{}
		}
		c.HistoryTies[tie]++
	}
	if day < c.First || c.First == "" {
		c.First = day
	}
	if day > c.Last {
		c.Last = day
	}
	c.Score = Score(c)
}

// sourceOf is the connector a person entry is from: the unit's source, else the prefix of the kb id.
func sourceOf(who, source string) string {
	if source != "" {
		return source
	}
	s, _, _ := strings.Cut(speaker.PersonID(who), "-")
	return s
}

// Score orders the list: weighted days of dealings.
func Score(c *entry.Contact) int {
	n := 0
	for t, v := range c.Ties {
		n += weight[t] * v
	}
	return n
}

// Commitments counts the promises either way between the user and each person, from the entries (⑤ and ⑤′). It
// replaces the commitment tie, so it may be called at any time.
func Commitments(list map[string]*entry.Contact, entries map[string]*entry.Entry, name func(who string) string) {
	count := map[string]int{}
	first := map[string]string{}
	last := map[string]string{}
	for _, e := range entries {
		if e.Commitment == nil || e.Deleted {
			continue
		}
		from, to := e.Commitment.From, e.Commitment.To
		var other string
		switch {
		case from == entry.WhoSelf && speaker.PersonID(to) != "":
			other = to
		case to == entry.WhoSelf && speaker.PersonID(from) != "":
			other = from
		default:
			continue
		}
		count[other]++
		if first[other] == "" || (e.First != "" && e.First < first[other]) {
			first[other] = e.First
		}
		if e.Last > last[other] {
			last[other] = e.Last
		}
	}
	for _, c := range list {
		delete(c.Ties, TieCommitment)
	}
	for who, n := range count {
		c := list[who]
		if c == nil {
			c = &entry.Contact{Person: who, Ties: map[string]int{}, First: first[who], Last: last[who], Source: sourceOf(who, "")}
			if name != nil {
				c.Name = name(who)
			}
			list[who] = c
		}
		c.Ties[TieCommitment] = n
		if last[who] > c.Last {
			c.Last = last[who]
		}
	}
	for _, c := range list {
		c.Score = Score(c)
	}
}

// On says whether a person is on the list: dealt with and not removed by the user (and not a generic nameless
// placeholder like "HR" or "对方"), or explicitly added by the user.
func On(list map[string]*entry.Contact, who string) bool {
	c := list[who]
	if c == nil {
		return false
	}
	switch c.Manual {
	case Added:
		return true
	case Removed:
		return false
	}
	if c.Name != "" && entry.IsGenericPersonName(c.Name) {
		return false
	}
	return c.Score > 0
}

// Set records the user's choice for a person (Added, Removed, or "" to go back to the counts). The counts go on
// being kept; the choice wins over them.
func Set(list map[string]*entry.Contact, who, name, choice, day string) {
	name = CanonicalName(name)
	c := list[who]
	if c == nil {
		c = &entry.Contact{Person: who, Name: name, Ties: map[string]int{}, First: day, Last: day, Source: sourceOf(who, "")}
		list[who] = c
	}
	if name != "" && c.Name == "" {
		c.Name = name
	}
	c.Manual = choice
}

// Ranked is the list in order: most dealings first (the user's additions with them), then the latest, then id.
// Removed people and generic placeholders are left out.
func Ranked(list map[string]*entry.Contact) []*entry.Contact {
	var out []*entry.Contact
	for who, c := range list {
		if On(list, who) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Last != out[j].Last {
			return out[i].Last > out[j].Last
		}
		return out[i].Person < out[j].Person
	})
	return out
}

// Names are the display names of everyone on the list, for "the content names someone the user deals with".
func Names(list map[string]*entry.Contact) []string {
	var out []string
	for who, c := range list {
		clean := CanonicalName(c.Name)
		if On(list, who) && clean != "" && !entry.IsGenericPersonName(clean) && !slices.Contains(out, clean) {
			out = append(out, clean)
		}
	}
	sort.Strings(out)
	return out
}

// AllNamesAndAliases returns every canonical display name and bound alias across active contacts, sorted.
func AllNamesAndAliases(list map[string]*entry.Contact) []string {
	var out []string
	addName := func(raw string) {
		clean := CanonicalName(raw)
		if clean == "" || entry.IsGenericPersonName(clean) || voice.Generic(clean) || slices.Contains(out, clean) {
			return
		}
		out = append(out, clean)
	}
	for who, c := range list {
		if !On(list, who) {
			continue
		}
		addName(c.Name)
		for _, al := range c.Aliases {
			addName(al)
		}
	}
	sort.Strings(out)
	return out
}

// ---- v0.5 Focus Roster & alias governance (§5.2) ---------------------------------------------------------------

// NormalizeFocusLimit clamps a configured focus_people_limit into [MinFocusLimit, MaxFocusLimit],
// defaulting non-positive values to DefaultFocusLimit.
func NormalizeFocusLimit(limit int) int {
	if limit <= 0 {
		return DefaultFocusLimit
	}
	if limit < MinFocusLimit {
		return MinFocusLimit
	}
	if limit > MaxFocusLimit {
		return MaxFocusLimit
	}
	return limit
}

// effectiveFocusLimit defaults <=0 to DefaultFocusLimit and caps at MaxFocusLimit, while allowing
// explicit small positive limits (1..MaxFocusLimit) for focused callers and tests.
func effectiveFocusLimit(limit int) int {
	if limit <= 0 {
		return DefaultFocusLimit
	}
	if limit > MaxFocusLimit {
		return MaxFocusLimit
	}
	return limit
}

// FocusHistoryTieWeight discounts historical-epoch dealings in Focus Roster scoring
// (PR-H4, design §5.7 "Focus Roster 排名按近期度加权"). It matches the 0.5 epoch weight
// used for evidence For counts. The full tie counts stay in Contact.Ties/Score and feed the
// person cards and the intersection list, where the historical relationship value is kept.
const FocusHistoryTieWeight = 0.5

// eraTieScores splits a contact's weighted tie score into current-era and historical-era
// parts. HistoryTies is the subset of Ties attributed to era=history dealings (ObserveEra);
// contacts without HistoryTies (all pre-H4 state and live-only contacts) are entirely
// current, so legacy ranking is unchanged.
func eraTieScores(c *entry.Contact) (live, history int) {
	if c == nil {
		return 0, 0
	}
	for t, v := range c.Ties {
		live += weight[t] * v
	}
	for t, v := range c.HistoryTies {
		history += weight[t] * v
	}
	live -= history // HistoryTies are counted inside Ties as well
	if live < 0 {
		live = 0
	}
	return live, history
}

// FocusDealScore is the era-weighted lifetime deal score behind Focus ranking: current
// dealings count at full tie weight, purely historical dealings at FocusHistoryTieWeight.
func FocusDealScore(c *entry.Contact) int {
	live, history := eraTieScores(c)
	return live + int(math.Round(float64(history)*FocusHistoryTieWeight))
}

// daysSinceDay returns the whole-day age of day relative to today (today minus day),
// clamped at 0 for future dates; ok is false when either value is not YYYY-MM-DD.
func daysSinceDay(day, today string) (int, bool) {
	tNow, err1 := time.Parse("2006-01-02", today)
	tDay, err2 := time.Parse("2006-01-02", day)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	age := int(tNow.Sub(tDay) / (24 * time.Hour))
	if age < 0 {
		age = 0
	}
	return age, true
}

// FocusRecencyTier is the primary Focus Roster ordering key (PR-H4):
//   - 0: current-era dealings with Last inside FocusRecencyDays (a recent live contact);
//   - 1: current-era dealings but stale;
//   - 2: every recorded dealing is historical-epoch (an imported old corpus contact).
//
// Tier-first ordering guarantees that contacts with a large historical message volume can
// never fill the focus_people_limit=25 slots ahead of recent live contacts; within a tier
// the era-weighted FocusScore and the existing recency boost decide.
func FocusRecencyTier(c *entry.Contact, today string) int {
	if c == nil {
		return 3
	}
	live, history := eraTieScores(c)
	// A legacy/hand-built contact may carry only a cached Score with no Ties map; that
	// Score represents real-time dealings and must not be demoted to the pure-history tier.
	// Tier 2 is reserved for contacts whose counted dealings are all historical (or that
	// have no score at all).
	if live <= 0 && (history > 0 || c.Score <= 0) {
		return 2
	}
	age, ok := daysSinceDay(c.Last, today)
	if !ok {
		return 1
	}
	if age <= FocusRecencyDays {
		return 0
	}
	return 1
}

// focusLess is the single ordering used by FocusRoster and RefreshFocusTiers so tier
// selection and tier assignment can never diverge.
func focusLess(xs []*entry.Contact, i, j int, today string) bool {
	ci, cj := xs[i], xs[j]
	if ti, tj := FocusRecencyTier(ci, today), FocusRecencyTier(cj, today); ti != tj {
		return ti < tj
	}
	fi, fj := FocusScore(ci, today), FocusScore(cj, today)
	if fi != fj {
		return fi > fj
	}
	si, sj := FocusDealScore(ci), FocusDealScore(cj)
	if si == 0 {
		si = ci.Score
	}
	if sj == 0 {
		sj = cj.Score
	}
	if si != sj {
		return si > sj
	}
	ri, rj := Score(ci), Score(cj)
	if ri == 0 {
		ri = ci.Score
	}
	if rj == 0 {
		rj = cj.Score
	}
	if ri != rj {
		return ri > rj
	}
	if ci.Last != cj.Last {
		return ci.Last > cj.Last
	}
	return ci.Person < cj.Person
}

// FocusScore computes the composite ranking score for Focus Roster selection:
// the era-weighted base interaction score (DM*3 + Commitment*3 + Mail*2 + Meeting*2 + Group*1,
// historical ties discounted) plus a recency boost for contacts active within
// FocusRecencyDays (60 days) of today.
func FocusScore(c *entry.Contact, today string) int {
	if c == nil {
		return 0
	}
	base := FocusDealScore(c)
	if base == 0 && c.Score > 0 {
		base = c.Score
	}
	if base <= 0 || today == "" || c.Last == "" {
		return base
	}
	age, ok := daysSinceDay(c.Last, today)
	if !ok {
		return base
	}
	switch {
	case age <= 30:
		return base + max(2, base/2)
	case age <= FocusRecencyDays:
		return base + max(1, base/4)
	default:
		return base
	}
}

// IsExcludedFromFocus reports whether c is explicitly excluded from Focus Roster deep portraits.
func IsExcludedFromFocus(c *entry.Contact) bool {
	if c == nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(c.Manual), Removed) ||
		strings.EqualFold(strings.TrimSpace(c.PortraitTier), entry.PortraitTierExcluded)
}

// FocusRoster selects the Focus Roster from list without mutating contacts:
//   - Excludes contacts with Manual=="removed" or PortraitTier=="excluded".
//   - Always includes manually specified contacts (Manual=="added") and contacts explicitly marked PortraitTier=="focus".
//   - Automatically fills up to limit (default 25) highest-scoring active contacts by FocusScore(c, today),
//     unioning with all manually added contacts.
//
// Results are returned sorted by FocusScore descending, then base Score descending, then Last descending, then Person.
func FocusRoster(list map[string]*entry.Contact, limit int, today string) []*entry.Contact {
	if len(list) == 0 {
		return nil
	}
	n := effectiveFocusLimit(limit)

	var autoEligible []*entry.Contact
	manualOrPinned := map[string]*entry.Contact{}

	for who, c := range list {
		if c == nil || IsExcludedFromFocus(c) {
			continue
		}
		tier := strings.ToLower(strings.TrimSpace(c.PortraitTier))
		if strings.EqualFold(strings.TrimSpace(c.Manual), Added) || tier == entry.PortraitTierFocus {
			manualOrPinned[who] = c
		}
		if On(list, who) {
			autoEligible = append(autoEligible, c)
		}
	}

	sortFocus := func(xs []*entry.Contact) {
		sort.SliceStable(xs, func(i, j int) bool { return focusLess(xs, i, j, today) })
	}

	sortFocus(autoEligible)
	selected := map[string]*entry.Contact{}
	autoPicked := 0
	for _, c := range autoEligible {
		if autoPicked >= n {
			break
		}
		selected[c.Person] = c
		autoPicked++
	}
	for who, c := range manualOrPinned {
		selected[who] = c
	}

	out := make([]*entry.Contact, 0, len(selected))
	for _, c := range selected {
		out = append(out, c)
	}
	sortFocus(out)
	return out
}

// RefreshFocusTiers recomputes PortraitTier ("focus" vs "standard") across list in place,
// preserving explicit "excluded" and Manual=="added"/"removed" choices:
// Top limit contacts by FocusScore plus all Manual=="added" contacts receive PortraitTier="focus";
// all other non-excluded contacts receive PortraitTier="standard".
func RefreshFocusTiers(list map[string]*entry.Contact, limit int, today string) []*entry.Contact {
	if len(list) == 0 {
		return nil
	}
	n := effectiveFocusLimit(limit)

	var autoEligible []*entry.Contact
	manualAdded := map[string]*entry.Contact{}

	for who, c := range list {
		if c == nil || IsExcludedFromFocus(c) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(c.Manual), Added) {
			manualAdded[who] = c
		}
		if On(list, who) {
			autoEligible = append(autoEligible, c)
		}
	}

	sort.SliceStable(autoEligible, func(i, j int) bool { return focusLess(autoEligible, i, j, today) })

	focusSet := map[string]bool{}
	for i := 0; i < len(autoEligible) && i < n; i++ {
		focusSet[autoEligible[i].Person] = true
	}
	for who := range manualAdded {
		focusSet[who] = true
	}

	var roster []*entry.Contact
	for who, c := range list {
		if c == nil || IsExcludedFromFocus(c) {
			continue
		}
		if focusSet[who] {
			c.PortraitTier = entry.PortraitTierFocus
			roster = append(roster, c)
		} else {
			c.PortraitTier = entry.PortraitTierStandard
		}
	}

	sort.SliceStable(roster, func(i, j int) bool { return focusLess(roster, i, j, today) })
	return roster
}

// SetFocus manually promotes a contact into the Focus Roster (Manual="added", PortraitTier="focus").
func SetFocus(list map[string]*entry.Contact, who, name, day string) *entry.Contact {
	Set(list, who, name, Added, day)
	c := list[who]
	c.PortraitTier = entry.PortraitTierFocus
	return c
}

// ExcludeFocus explicitly excludes a contact from the Focus Roster (PortraitTier="excluded").
// If Manual was "added", it is cleared so entry.IsFocusContact returns false.
func ExcludeFocus(list map[string]*entry.Contact, who, name, day string) *entry.Contact {
	name = CanonicalName(name)
	c := list[who]
	if c == nil {
		c = &entry.Contact{Person: who, Name: name, Ties: map[string]int{}, First: day, Last: day, Source: sourceOf(who, "")}
		list[who] = c
	}
	if name != "" && c.Name == "" {
		c.Name = name
	}
	if strings.EqualFold(strings.TrimSpace(c.Manual), Added) {
		c.Manual = ""
	}
	c.PortraitTier = entry.PortraitTierExcluded
	return c
}

// ClearFocusOverride resets a contact's manual focus/exclusion override so it returns to automatic ranking.
func ClearFocusOverride(list map[string]*entry.Contact, who string) {
	c := list[who]
	if c == nil {
		return
	}
	c.Manual = ""
	c.PortraitTier = ""
}

// CreateLocalContact creates or updates a plugin-local Focus contact (LocalOnly=true) for a person who
// has no KB person entry yet (e.g. referenced only by nickname or pinyin), with optional bound aliases.
func CreateLocalContact(list map[string]*entry.Contact, idSlug, name string, aliases []string, day string) *entry.Contact {
	cleanName := CanonicalName(name)
	slug := strings.TrimSpace(idSlug)
	if slug == "" {
		slug = norm.Q(cleanName)
	}
	if slug == "" {
		return nil
	}
	who := slug
	if !strings.HasPrefix(who, "person:") {
		if !strings.HasPrefix(who, "local-") {
			who = "local-" + who
		}
		who = speaker.PersonRef(who)
	}
	c := SetFocus(list, who, cleanName, day)
	c.LocalOnly = true
	if c.Source == "" {
		c.Source = "local"
	}
	for _, al := range aliases {
		AddAlias(list, who, al)
	}
	return c
}

// AddAlias binds an alias (nickname, English name, pinyin, short name) to a contact.
// Returns true when the alias was newly added.
func AddAlias(list map[string]*entry.Contact, who, alias string) bool {
	c := list[who]
	if c == nil {
		return false
	}
	clean := CanonicalName(alias)
	q := norm.Q(clean)
	if q == "" || entry.IsGenericPersonName(clean) || voice.Generic(clean) {
		return false
	}
	if norm.Q(c.Name) == q {
		return false
	}
	for _, existing := range c.Aliases {
		if norm.Q(existing) == q {
			return false
		}
	}
	c.Aliases = append(c.Aliases, clean)
	return true
}

// RemoveAlias unbinds an alias from a contact. Returns true if removed.
func RemoveAlias(list map[string]*entry.Contact, who, alias string) bool {
	c := list[who]
	if c == nil {
		return false
	}
	q := norm.Q(CanonicalName(alias))
	if q == "" {
		return false
	}
	before := len(c.Aliases)
	c.Aliases = slices.DeleteFunc(c.Aliases, func(a string) bool { return norm.Q(a) == q })
	return len(c.Aliases) != before
}

// SetAliases replaces a contact's bound aliases with a cleaned, deduplicated list.
func SetAliases(list map[string]*entry.Contact, who string, aliases []string) {
	c := list[who]
	if c == nil {
		return
	}
	c.Aliases = nil
	for _, al := range aliases {
		AddAlias(list, who, al)
	}
}

// ResolveMention resolves a raw mention (person ref, canonical name, or bound alias) to a single canonical
// card key (Key(merges, person)). Ambiguous names/aliases matching multiple distinct people return ("", false).
func ResolveMention(list map[string]*entry.Contact, merges []entry.PersonMerge, mention string) (string, bool) {
	raw := strings.TrimSpace(mention)
	if raw == "" || len(list) == 0 {
		return "", false
	}
	if strings.HasPrefix(raw, "person:") {
		if _, ok := list[raw]; ok {
			return Key(merges, raw), true
		}
	}
	q := norm.Q(CanonicalName(raw))
	if q == "" {
		return "", false
	}
	matches := map[string]bool{}
	for who, c := range list {
		if c == nil || strings.EqualFold(strings.TrimSpace(c.Manual), Removed) {
			continue
		}
		key := Key(merges, who)
		if norm.Q(CanonicalName(c.Name)) == q || norm.Q(speaker.PersonID(who)) == q {
			matches[key] = true
			continue
		}
		for _, al := range c.Aliases {
			if norm.Q(CanonicalName(al)) == q {
				matches[key] = true
				break
			}
		}
	}
	for _, m := range merges {
		if len(m.Persons) > 0 && norm.Q(CanonicalName(m.Name)) == q {
			matches[m.Persons[0]] = true
		}
	}
	if len(matches) != 1 {
		return "", false
	}
	for key := range matches {
		return key, true
	}
	return "", false
}

// ResolveMentionsInText returns sorted, deduplicated canonical card keys for every contact unambiguously
// mentioned in text by canonical name or bound alias.
func ResolveMentionsInText(list map[string]*entry.Contact, merges []entry.PersonMerge, text string) []string {
	qText := norm.Q(text)
	if qText == "" || len(list) == 0 {
		return nil
	}
	// Map each canonical alias/name token -> distinct card keys that claim it.
	tokenToKeys := map[string][]string{}
	addToken := func(raw, key string) {
		clean := CanonicalName(raw)
		if clean == "" || entry.IsGenericPersonName(clean) || voice.Generic(clean) {
			return
		}
		q := norm.Q(clean)
		if len([]rune(q)) < 2 {
			return
		}
		if !slices.Contains(tokenToKeys[q], key) {
			tokenToKeys[q] = append(tokenToKeys[q], key)
		}
	}
	for who, c := range list {
		if c == nil || strings.EqualFold(strings.TrimSpace(c.Manual), Removed) {
			continue
		}
		key := Key(merges, who)
		addToken(c.Name, key)
		for _, al := range c.Aliases {
			addToken(al, key)
		}
	}
	var out []string
	for tok, keys := range tokenToKeys {
		if len(keys) != 1 {
			continue // ambiguous alias across multiple contacts
		}
		if strings.Contains(qText, tok) && !slices.Contains(out, keys[0]) {
			out = append(out, keys[0])
		}
	}
	sort.Strings(out)
	return out
}
