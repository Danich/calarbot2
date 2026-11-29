package main

import (
	"database/sql"
)

// LoreReader reads the aiAnswer lore tables from the shared sqlite file.
// It never writes: the tables belong to aiAnswer and may not exist yet.
type LoreReader struct {
	db *sql.DB
}

type LoreChat struct {
	ID    int64
	Title string
	Type  string
}

type LorePersona struct {
	ID  int64
	Key string
}

func NewLoreReader(path string) (*LoreReader, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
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
		SELECT l.chat_id, COALESCE(c.title, ''), COALESCE(c.type, '')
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
		if err := rows.Scan(&c.ID, &c.Title, &c.Type); err != nil {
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
		SELECT l.persona_id, COALESCE(p.key, '')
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
		if err := rows.Scan(&p.ID, &p.Key); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
