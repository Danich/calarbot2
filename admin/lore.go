package main

import (
	"database/sql"

	_ "modernc.org/sqlite"
)

// LoreReader reads the aiAnswer lore tables from the shared sqlite file.
// It never writes: the tables belong to aiAnswer and may not exist yet, and the
// handle itself refuses writes (query_only), so the promise is not just a
// convention of the queries below.
type LoreReader struct {
	db *sql.DB
}

type LoreChat struct {
	ID    int64
	Title string
}

type LorePersona struct {
	ID  int64
	Key string
	// LastTS is the newest record's ts; the page defaults to the persona with
	// the largest one, while the list itself stays in key order.
	LastTS int64
}

func NewLoreReader(path string) (*LoreReader, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=query_only(true)")
	if err != nil {
		return nil, err
	}
	return &LoreReader{db: db}, nil
}

func (r *LoreReader) Close() error { return r.db.Close() }

// HasLore reports whether aiAnswer has created the lore table yet; every other
// query would fail without it.
func (r *LoreReader) HasLore() (bool, error) {
	var n int
	err := r.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'lore'`).Scan(&n)
	return n > 0, err
}

// Chats lists chats that have at least one lore record, newest record first.
// LEFT JOIN keeps a chat the panel has no row for instead of hiding its lore.
func (r *LoreReader) Chats() ([]LoreChat, error) {
	rows, err := r.db.Query(`
		SELECT l.chat_id, COALESCE(c.title, '')
		FROM lore l LEFT JOIN chats c ON c.id = l.chat_id
		GROUP BY l.chat_id
		ORDER BY MAX(l.ts) DESC, l.chat_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoreChat
	for rows.Next() {
		var c LoreChat
		if err := rows.Scan(&c.ID, &c.Title); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Personas lists personas that have lore in the chat. A persona deleted from
// the personas table keeps its records, so it is listed with an empty Key.
func (r *LoreReader) Personas(chatID int64) ([]LorePersona, error) {
	rows, err := r.db.Query(`
		SELECT l.persona_id, COALESCE(p.key, ''), MAX(l.ts)
		FROM lore l LEFT JOIN personas p ON p.id = l.persona_id
		WHERE l.chat_id = ?
		GROUP BY l.persona_id
		ORDER BY COALESCE(p.key, ''), l.persona_id`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LorePersona
	for rows.Next() {
		var p LorePersona
		if err := rows.Scan(&p.ID, &p.Key, &p.LastTS); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// LoreEntry is one lore record. Events (level 0) and summaries (higher levels)
// share the type; CoveredTS is the covering summary's ts, 0 when not covered or
// when that summary row is gone.
type LoreEntry struct {
	ID        int64
	Level     int
	Text      string
	TS        int64
	Covered   bool
	CoveredTS int64
}

// Records returns newest-first records of one (chat, persona). The self-join is
// LEFT so a dangling covered_by still yields the record, with a NULL covering ts.
func (r *LoreReader) Records(chatID, personaID int64, withCovered bool, limit int) ([]LoreEntry, error) {
	q := `
		SELECT l.id, l.level, l.text, l.ts, l.covered_by IS NOT NULL, c.ts
		FROM lore l LEFT JOIN lore c ON c.id = l.covered_by
		WHERE l.chat_id = ? AND l.persona_id = ?`
	if !withCovered {
		q += ` AND l.covered_by IS NULL`
	}
	q += ` ORDER BY l.id DESC LIMIT ?`
	rows, err := r.db.Query(q, chatID, personaID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoreEntry
	for rows.Next() {
		var e LoreEntry
		var coveredTS sql.NullInt64
		if err := rows.Scan(&e.ID, &e.Level, &e.Text, &e.TS, &e.Covered, &coveredTS); err != nil {
			return nil, err
		}
		e.CoveredTS = coveredTS.Int64
		out = append(out, e)
	}
	return out, rows.Err()
}

type LoreCounts struct {
	Live    int
	Covered int
}

func (r *LoreReader) Counts(chatID, personaID int64) (LoreCounts, error) {
	var c LoreCounts
	err := r.db.QueryRow(`
		SELECT COALESCE(SUM(covered_by IS NULL), 0), COALESCE(SUM(covered_by IS NOT NULL), 0)
		FROM lore WHERE chat_id = ? AND persona_id = ?`, chatID, personaID).Scan(&c.Live, &c.Covered)
	return c, err
}
