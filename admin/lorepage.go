package main

import (
	"embed"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"time"
)

// loreLimit bounds one render: a long-lived chat accumulates thousands of
// events, and the screen is for skimming the recent biography, not a dump.
const loreLimit = 200

//go:embed templates/lore.html
var loreTemplateFS embed.FS

var loreTemplate = template.Must(template.ParseFS(loreTemplateFS, "templates/lore.html"))

type LorePage struct {
	Reader *LoreReader
}

type loreChatOption struct {
	ID       int64
	Label    string
	Selected bool
}

type lorePersonaOption struct {
	Token    string
	Label    string
	Selected bool
}

type loreRecordView struct {
	LevelLabel      string
	Level           int
	Text            string
	TimeText        string
	Covered         bool
	CoveredTimeText string
}

type loreView struct {
	Chats       []loreChatOption
	Personas    []lorePersonaOption
	Records     []loreRecordView
	Counts      LoreCounts
	ShowCovered bool
	Truncated   bool
	Limit       int
}

// personaToken is what the persona dropdown submits and shows: the key, or the
// raw id for a persona whose row is gone, so it stays selectable and visible.
func personaToken(p LorePersona) string {
	if p.Key != "" {
		return p.Key
	}
	return strconv.FormatInt(p.ID, 10)
}

func loreLevelLabel(level int) string {
	switch {
	case level <= 0:
		return "событие"
	case level == 1:
		return "сводка"
	default:
		return "глава"
	}
}

func (p *LorePage) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// The reader's other methods fail with a raw "no such table" on a bot
		// built without aiAnswer, so absence is answered here.
		has, err := p.Reader.HasLore()
		if err != nil {
			log.Printf("check lore tables: %v", err)
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		if !has {
			http.NotFound(w, r)
			return
		}

		q := r.URL.Query()
		chatID, hasChat := int64(0), false
		if raw := q.Get("chat"); raw != "" {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				http.Error(w, "bad chat id", http.StatusBadRequest)
				return
			}
			chatID, hasChat = id, true
		}

		view, err := p.view(chatID, hasChat, q.Get("persona"), q.Get("covered") == "1")
		if err != nil {
			log.Printf("build lore page: %v", err)
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := loreTemplate.Execute(w, view); err != nil {
			log.Printf("render lore page: %v", err)
		}
	}
}

func (p *LorePage) view(chatID int64, hasChat bool, personaKey string, showCovered bool) (loreView, error) {
	view := loreView{ShowCovered: showCovered, Limit: loreLimit}

	chats, err := p.Reader.Chats()
	if err != nil {
		return view, err
	}
	if !hasChat && len(chats) > 0 {
		chatID = chats[0].ID
	}
	for _, c := range chats {
		// The id disambiguates chats that share a title.
		label := strconv.FormatInt(c.ID, 10)
		if c.Title != "" {
			label = c.Title + " (" + label + ")"
		}
		view.Chats = append(view.Chats, loreChatOption{ID: c.ID, Label: label, Selected: c.ID == chatID})
	}

	personas, err := p.Reader.Personas(chatID)
	if err != nil {
		return view, err
	}
	if len(personas) == 0 {
		return view, nil
	}
	// The dropdown is in key order, but the default is the persona with the
	// newest record: after a persona swap that is the live biography.
	chosen := personas[0]
	for _, ps := range personas {
		if ps.LastTS > chosen.LastTS {
			chosen = ps
		}
	}
	for _, ps := range personas {
		if personaKey != "" && personaToken(ps) == personaKey {
			chosen = ps
		}
	}
	for _, ps := range personas {
		view.Personas = append(view.Personas, lorePersonaOption{Token: personaToken(ps), Label: personaToken(ps), Selected: ps.ID == chosen.ID})
	}

	records, err := p.Reader.Records(chatID, chosen.ID, showCovered, loreLimit+1)
	if err != nil {
		return view, err
	}
	if view.Counts, err = p.Reader.Counts(chatID, chosen.ID); err != nil {
		return view, err
	}
	// One extra row tells "exactly loreLimit" apart from "more were cut".
	view.Truncated = len(records) > loreLimit
	if view.Truncated {
		records = records[:loreLimit]
	}
	for _, rec := range records {
		rv := loreRecordView{
			Level:      rec.Level,
			LevelLabel: loreLevelLabel(rec.Level),
			Text:       rec.Text,
			TimeText:   time.Unix(rec.TS, 0).Format("02.01.2006 15:04"),
			Covered:    rec.Covered,
		}
		if rec.Covered && rec.CoveredTS != 0 {
			rv.CoveredTimeText = time.Unix(rec.CoveredTS, 0).Format("02.01.2006 15:04")
		}
		view.Records = append(view.Records, rv)
	}
	return view, nil
}
