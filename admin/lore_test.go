package main

import (
	"database/sql"
	"path/filepath"
	"testing"

	"calarbot2/settings"
)

// The DDL is copied from modules/aiAnswer/store/store.go: the panel never
// creates these tables itself, so only the fixture may.
const loreFixtureDDL = `
	CREATE TABLE IF NOT EXISTS personas (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		key           TEXT NOT NULL UNIQUE,
		name          TEXT NOT NULL,
		system_prompt TEXT NOT NULL,
		source        TEXT NOT NULL,
		created_at    INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS lore (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		chat_id    INTEGER NOT NULL,
		persona_id INTEGER NOT NULL,
		level      INTEGER NOT NULL,
		text       TEXT NOT NULL,
		ts         INTEGER NOT NULL,
		covered_by INTEGER
	);
	CREATE INDEX IF NOT EXISTS idx_lore ON lore(chat_id, persona_id, level, id);
`

func newLoreFixture(t *testing.T, withLoreTables bool) (*LoreReader, *sql.DB) {
	t.Helper()
	_, r, raw := newLoreFixtureWithStore(t, withLoreTables)
	return r, raw
}

// newLoreFixtureWithStore also returns the settings store: page tests need a
// Page whose Store and Lore reader sit on the same database file.
func newLoreFixtureWithStore(t *testing.T, withLoreTables bool) (*settings.Store, *LoreReader, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lore.db")
	s, err := settings.New(path)
	if err != nil {
		t.Fatalf("settings.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	raw, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	if withLoreTables {
		if _, err := raw.Exec(loreFixtureDDL); err != nil {
			t.Fatalf("lore DDL: %v", err)
		}
	}

	r, err := NewLoreReader(path)
	if err != nil {
		t.Fatalf("NewLoreReader: %v", err)
	}
	t.Cleanup(func() { r.Close() })
	return s, r, raw
}

func insertPersona(t *testing.T, db *sql.DB, id int64, key string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO personas (id, key, name, system_prompt, source, created_at) VALUES (?, ?, ?, '', 'test', 0)`, id, key, key)
	if err != nil {
		t.Fatalf("insert persona: %v", err)
	}
}

// coveredBy nil means the record is live.
func insertLore(t *testing.T, db *sql.DB, chatID, personaID int64, level int, text string, ts int64, coveredBy any) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO lore (chat_id, persona_id, level, text, ts, covered_by) VALUES (?, ?, ?, ?, ?, ?)`,
		chatID, personaID, level, text, ts, coveredBy)
	if err != nil {
		t.Fatalf("insert lore: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}
	return id
}

func insertChat(t *testing.T, db *sql.DB, id int64, typ, title string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO chats (id, type, title, first_seen, last_seen) VALUES (?, ?, ?, 1, 1)`, id, typ, title)
	if err != nil {
		t.Fatalf("insert chat: %v", err)
	}
}

func TestHasLoreIsFalseWithoutTheTable(t *testing.T) {
	r, _ := newLoreFixture(t, false)
	got, err := r.HasLore()
	if err != nil {
		t.Fatalf("HasLore: %v", err)
	}
	if got {
		t.Fatal("HasLore = true, want false")
	}
}

func TestHasLoreIsTrueWithTheTable(t *testing.T) {
	r, _ := newLoreFixture(t, true)
	got, err := r.HasLore()
	if err != nil {
		t.Fatalf("HasLore: %v", err)
	}
	if !got {
		t.Fatal("HasLore = false, want true")
	}
}

func TestChatsListsOnlyChatsWithLore(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, -1, "supergroup", "with lore")
	insertChat(t, db, -2, "supergroup", "without lore")
	insertLore(t, db, -1, 1, 0, "x", 10, nil)

	chats, err := r.Chats()
	if err != nil {
		t.Fatalf("Chats: %v", err)
	}
	if len(chats) != 1 {
		t.Fatalf("len = %d, want 1: %+v", len(chats), chats)
	}
	if want := (LoreChat{ID: -1, Title: "with lore"}); chats[0] != want {
		t.Fatalf("got %+v, want %+v", chats[0], want)
	}
}

func TestChatsOrderNewestRecordFirst(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, -1, "supergroup", "A")
	insertChat(t, db, -2, "supergroup", "B")
	insertLore(t, db, -1, 1, 0, "a", 100, nil)
	insertLore(t, db, -2, 1, 0, "b", 200, nil)

	chats, err := r.Chats()
	if err != nil {
		t.Fatalf("Chats: %v", err)
	}
	if len(chats) != 2 || chats[0].ID != -2 || chats[1].ID != -1 {
		t.Fatalf("order = %+v, want -2 then -1", chats)
	}
}

func TestChatsKeepsEmptyTitle(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 42, "private", "")
	insertLore(t, db, 42, 1, 0, "x", 10, nil)
	// A chat the panel has never seen must stay listed too.
	insertLore(t, db, 77, 1, 0, "y", 5, nil)

	chats, err := r.Chats()
	if err != nil {
		t.Fatalf("Chats: %v", err)
	}
	if len(chats) != 2 {
		t.Fatalf("len = %d, want 2: %+v", len(chats), chats)
	}
	if chats[0].ID != 42 || chats[0].Title != "" {
		t.Fatalf("known chat = %+v", chats[0])
	}
	if chats[1].ID != 77 || chats[1].Title != "" {
		t.Fatalf("unknown chat = %+v", chats[1])
	}
}

func TestPersonasListsBothPersonasOfAChat(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertPersona(t, db, 1, "zeta")
	insertPersona(t, db, 2, "alpha")
	insertLore(t, db, -1, 1, 0, "x", 10, nil)
	insertLore(t, db, -1, 1, 1, "x2", 11, nil)
	insertLore(t, db, -1, 2, 0, "y", 12, nil)

	ps, err := r.Personas(-1)
	if err != nil {
		t.Fatalf("Personas: %v", err)
	}
	want := []LorePersona{{ID: 2, Key: "alpha", LastTS: 12}, {ID: 1, Key: "zeta", LastTS: 11}}
	if len(ps) != 2 || ps[0] != want[0] || ps[1] != want[1] {
		t.Fatalf("got %+v, want %+v", ps, want)
	}
}

func TestPersonasIgnoresOtherChats(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertPersona(t, db, 1, "a")
	insertPersona(t, db, 2, "b")
	insertLore(t, db, -1, 1, 0, "x", 10, nil)
	insertLore(t, db, -2, 2, 0, "y", 10, nil)

	ps, err := r.Personas(-1)
	if err != nil {
		t.Fatalf("Personas: %v", err)
	}
	if len(ps) != 1 || ps[0].ID != 1 {
		t.Fatalf("got %+v, want only persona 1", ps)
	}
}

func TestPersonasKeepsPersonaWithNoPersonaRow(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertLore(t, db, -1, 9, 0, "x", 10, nil)

	ps, err := r.Personas(-1)
	if err != nil {
		t.Fatalf("Personas: %v", err)
	}
	if len(ps) != 1 || ps[0].ID != 9 || ps[0].Key != "" || ps[0].LastTS != 10 {
		t.Fatalf("got %+v, want ID 9 with empty key", ps)
	}
}

func TestRecordsReturnsLiveOnlyByDefault(t *testing.T) {
	r, db := newLoreFixture(t, true)
	summary := insertLore(t, db, -1, 1, 1, "summary", 30, nil)
	insertLore(t, db, -1, 1, 0, "absorbed", 10, summary)
	live := insertLore(t, db, -1, 1, 0, "live", 20, nil)

	got, err := r.Records(-1, 1, false, 100)
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2: %+v", len(got), got)
	}
	for _, e := range got {
		if e.Covered {
			t.Fatalf("covered record leaked into live listing: %+v", e)
		}
		if e.ID != live && e.ID != summary {
			t.Fatalf("unexpected record %+v", e)
		}
	}
}

func TestRecordsNewestFirst(t *testing.T) {
	r, db := newLoreFixture(t, true)
	a := insertLore(t, db, -1, 1, 0, "a", 10, nil)
	b := insertLore(t, db, -1, 1, 0, "b", 5, nil) // older ts, newer id: order is by id
	c := insertLore(t, db, -1, 1, 1, "c", 20, nil)

	got, err := r.Records(-1, 1, false, 100)
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(got) != 3 || got[0].ID != c || got[1].ID != b || got[2].ID != a {
		t.Fatalf("order = %+v, want ids %d, %d, %d", got, c, b, a)
	}
	if got[0].Level != 1 || got[0].Text != "c" || got[0].TS != 20 {
		t.Fatalf("fields = %+v", got[0])
	}
}

func TestRecordsWithCoveredCarriesCoveringTime(t *testing.T) {
	r, db := newLoreFixture(t, true)
	summary := insertLore(t, db, -1, 1, 1, "summary", 300, nil)
	absorbed := insertLore(t, db, -1, 1, 0, "absorbed", 10, summary)

	got, err := r.Records(-1, 1, true, 100)
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2: %+v", len(got), got)
	}
	for _, e := range got {
		switch e.ID {
		case absorbed:
			if !e.Covered || e.CoveredTS != 300 {
				t.Fatalf("absorbed = %+v, want Covered with CoveredTS 300", e)
			}
		case summary:
			if e.Covered || e.CoveredTS != 0 {
				t.Fatalf("summary = %+v, want live", e)
			}
		}
	}
}

func TestRecordsSurvivesMissingSummaryRow(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertLore(t, db, -1, 1, 0, "orphan", 10, 9999)

	got, err := r.Records(-1, 1, true, 100)
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(got) != 1 || !got[0].Covered || got[0].CoveredTS != 0 {
		t.Fatalf("got %+v, want one Covered record with CoveredTS 0", got)
	}
}

func TestRecordsRespectsLimit(t *testing.T) {
	r, db := newLoreFixture(t, true)
	for i := 0; i < 5; i++ {
		insertLore(t, db, -1, 1, 0, "x", int64(i), nil)
	}

	got, err := r.Records(-1, 1, false, 3)
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
}

func TestCountsSplitsLiveAndCovered(t *testing.T) {
	r, db := newLoreFixture(t, true)
	summary := insertLore(t, db, -1, 1, 1, "s", 30, nil)
	insertLore(t, db, -1, 1, 0, "a", 10, summary)
	insertLore(t, db, -1, 1, 0, "b", 11, summary)
	insertLore(t, db, -1, 1, 0, "c", 20, nil)
	// Other chat and other persona must not be counted.
	insertLore(t, db, -2, 1, 0, "d", 20, nil)
	insertLore(t, db, -1, 2, 0, "e", 20, nil)

	got, err := r.Counts(-1, 1)
	if err != nil {
		t.Fatalf("Counts: %v", err)
	}
	if want := (LoreCounts{Live: 2, Covered: 2}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestLoreReaderRefusesWrites(t *testing.T) {
	r, _ := newLoreFixture(t, true)
	if _, err := r.db.Exec(`INSERT INTO lore (chat_id, persona_id, level, text, ts) VALUES (1, 1, 0, 'x', 1)`); err == nil {
		t.Fatal("write through the reader succeeded; handle must be query_only")
	}
}
