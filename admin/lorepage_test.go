package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func getLore(t *testing.T, r *LoreReader, query string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/lore"+query, nil)
	rec := httptest.NewRecorder()
	(&LorePage{Reader: r}).Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func loreDate(ts int64) string { return time.Unix(ts, 0).Format("02.01.2006 15:04") }

func TestLorePageRendersRecords(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Pigeons")
	insertPersona(t, db, 1, "dove")
	insertLore(t, db, 10, 1, 0, "pecked a crumb", 1700000000, nil)

	code, body := getLore(t, r, "")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	for _, want := range []string{"pecked a crumb", "событие", loreDate(1700000000)} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q", want)
		}
	}
}

func TestLorePageDefaultsToFreshestChat(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Old")
	insertChat(t, db, 20, "group", "Fresh")
	insertPersona(t, db, 1, "dove")
	insertLore(t, db, 10, 1, 0, "old story", 1000, nil)
	insertLore(t, db, 20, 1, 0, "fresh story", 2000, nil)

	_, body := getLore(t, r, "")
	if !strings.Contains(body, "fresh story") || strings.Contains(body, "old story") {
		t.Errorf("expected only the freshest chat's records:\n%s", body)
	}
}

func TestLorePageSelectedPersonaWins(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Pigeons")
	insertPersona(t, db, 1, "alpha")
	insertPersona(t, db, 2, "beta")
	insertLore(t, db, 10, 1, 0, "alpha story", 1000, nil)
	insertLore(t, db, 10, 2, 0, "beta story", 2000, nil)

	_, body := getLore(t, r, "?chat=10&persona=beta")
	if !strings.Contains(body, "beta story") || strings.Contains(body, "alpha story") {
		t.Errorf("expected only beta's records:\n%s", body)
	}
}

func TestLorePageDefaultsToNewestPersona(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Pigeons")
	insertPersona(t, db, 1, "alpha")
	insertPersona(t, db, 2, "beta")
	// alpha sorts first by key, but beta holds the newest record.
	insertLore(t, db, 10, 1, 0, "alpha story", 1000, nil)
	insertLore(t, db, 10, 2, 0, "beta story", 2000, nil)

	_, body := getLore(t, r, "")
	if !strings.Contains(body, "beta story") || strings.Contains(body, "alpha story") {
		t.Errorf("expected the newest persona's records:\n%s", body)
	}
	if !strings.Contains(body, `<option value="beta" selected>`) {
		t.Errorf("beta should be selected:\n%s", body)
	}
}

func TestLorePageChatOptionCarriesID(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, -1001234, "group", "Голуби")
	insertPersona(t, db, 1, "dove")
	insertLore(t, db, -1001234, 1, 0, "story", 1000, nil)

	_, body := getLore(t, r, "")
	if !strings.Contains(body, "Голуби (-1001234)") {
		t.Errorf("chat option should show title and id:\n%s", body)
	}
}

func TestLorePageOrphanPersonaShowsID(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Pigeons")
	insertLore(t, db, 10, 9, 0, "orphan story", 1000, nil)

	_, body := getLore(t, r, "")
	if !strings.Contains(body, ">9</option>") {
		t.Errorf("persona without a row should fall back to its id:\n%s", body)
	}
}

func TestLorePageSelectsAreLabeled(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Pigeons")
	insertPersona(t, db, 1, "dove")
	insertLore(t, db, 10, 1, 0, "story", 1000, nil)

	_, body := getLore(t, r, "")
	for _, want := range []string{"<span>Чат</span>", "<span>Персона</span>"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q", want)
		}
	}
}

func TestLorePageEmptyTitleShowsID(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 777, "group", "")
	insertPersona(t, db, 1, "dove")
	insertLore(t, db, 777, 1, 0, "story", 1000, nil)

	_, body := getLore(t, r, "")
	if !strings.Contains(body, ">777</option>") {
		t.Errorf("chat option should fall back to the id:\n%s", body)
	}
}

func TestLorePageBadChatIDIs400(t *testing.T) {
	r, _ := newLoreFixture(t, true)
	if code, _ := getLore(t, r, "?chat=nope"); code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", code)
	}
}

func TestLorePageUnknownChatIsEmptyState(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Pigeons")
	insertPersona(t, db, 1, "dove")
	insertLore(t, db, 10, 1, 0, "story", 1000, nil)

	code, body := getLore(t, r, "?chat=-999")
	if code != http.StatusOK || !strings.Contains(body, "Лор пока пуст") {
		t.Errorf("status = %d, body:\n%s", code, body)
	}
}

func TestLorePageCoveredParamShowsCovered(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Pigeons")
	insertPersona(t, db, 1, "dove")
	sum := insertLore(t, db, 10, 1, 1, "the summary", 3000, nil)
	insertLore(t, db, 10, 1, 0, "absorbed event", 1000, sum)

	_, hidden := getLore(t, r, "?chat=10")
	if strings.Contains(hidden, "absorbed event") {
		t.Errorf("covered record shown without covered=1")
	}
	_, shown := getLore(t, r, "?chat=10&covered=1")
	for _, want := range []string{"absorbed event", "сводка", loreDate(1000), "в сводке от " + loreDate(3000)} {
		if !strings.Contains(shown, want) {
			t.Errorf("body lacks %q", want)
		}
	}
}

func TestLorePageSaysWhenTruncated(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Pigeons")
	insertPersona(t, db, 1, "dove")
	for i := 0; i < loreLimit; i++ {
		insertLore(t, db, 10, 1, 0, fmt.Sprintf("event %d", i), int64(1000+i), nil)
	}
	if _, body := getLore(t, r, ""); strings.Contains(body, "показаны последние") {
		t.Errorf("false truncation notice at exactly loreLimit records")
	}

	insertLore(t, db, 10, 1, 0, "one more", 99999, nil)
	if _, body := getLore(t, r, ""); !strings.Contains(body, "показаны последние") {
		t.Errorf("truncation notice missing above loreLimit")
	}
}

func TestLoreRouteIs404WithoutLoreTables(t *testing.T) {
	r, _ := newLoreFixture(t, false)
	if code, _ := getLore(t, r, ""); code != http.StatusNotFound {
		t.Errorf("status = %d; want 404", code)
	}
}

func TestLorePageOrphanPersonaIsSelectable(t *testing.T) {
	r, db := newLoreFixture(t, true)
	insertChat(t, db, 10, "group", "Pigeons")
	insertPersona(t, db, 1, "dove")
	insertLore(t, db, 10, 1, 0, "dove story", 2000, nil)
	insertLore(t, db, 10, 9, 0, "orphan story", 1000, nil)

	_, body := getLore(t, r, "?chat=10&persona=9")
	if !strings.Contains(body, "orphan story") || strings.Contains(body, "dove story") {
		t.Errorf("expected only the orphan's records:\n%s", body)
	}
}
