package bookcatalog

import (
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/access"
)

func TestPopularThresholdThreeAccounts(t *testing.T) {
	f := newDBFixture(t)
	f.addLibrary(t, 930010, f.org, "ebooks")
	f.addLibrary(t, 930011, f.otherOrg, "ebooks")
	f.addItem(t, "two", "ebook", "Two Readers", "A", 930010, nil)
	f.addItem(t, "three", "ebook", "Three Readers", "Jane Roe", 930010, map[string]string{"isbn": "9780441013593"})
	f.addItem(t, "foreign", "ebook", "Foreign", "C", 930011, nil)
	readers := make([]int, 3)
	for i := range readers {
		readers[i] = f.addUser(t, f.org)
	}
	read := func(user int, content string, file int) {
		f.exec(t, `INSERT INTO ebook_reader_progress(user_id,profile_id,content_id,file_id,location,progress) VALUES($1,'p',$2,$3,'x',0.1)`, user, content, file)
	}
	read(readers[0], "two", f.files["two"])
	read(readers[1], "two", f.files["two"])
	for _, u := range readers {
		read(u, "three", f.files["three"])
	}
	// Three accounts of another organization read "foreign": absent here.
	for i := 0; i < 3; i++ {
		read(f.addUser(t, f.otherOrg), "foreign", f.files["foreign"])
	}
	repo := NewPopularRepo(f.pool)
	got, err := repo.Popular(t.Context(), f.org, KindEbook, access.Scope{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].LibraryItemID != "three" || got[0].Title != "Three Readers" ||
		len(got[0].Authors) != 1 || got[0].Authors[0] != "Jane Roe" || len(got[0].ISBNs) != 1 || got[0].ISBNs[0] != "9780441013593" {
		t.Fatalf("popular: %+v", got)
	}
	// A profile whose scope lacks the library gets nothing.
	none, err := repo.Popular(t.Context(), f.org, KindEbook, access.Scope{AllowedLibraryIDs: []int{930011}, LibrariesRestricted: true}, 10)
	if err != nil || len(none) != 0 {
		t.Errorf("out of scope: %+v %v", none, err)
	}
	// Requests: two accounts do not make a book popular, three do, other orgs never count.
	asked := []int{f.addUser(t, f.org), f.addUser(t, f.org), f.addUser(t, f.org)}
	// Two open asks plus a cancelled and a declined one: only two count.
	f.addRequest(t, f.org, "book", "Asked Twice", "A", "9780306406157", asked[0], "p", "active", "2")
	f.addRequest(t, f.org, "book", "Asked Twice", "A", "9780306406157", asked[1], "p", "completed", "3")
	f.addRequest(t, f.org, "book", "Asked Twice", "A", "9780306406157", asked[2], "p", "cancelled", "3")
	f.addRequest(t, f.org, "book", "Asked Twice", "A", "9780306406157", f.addUser(t, f.org), "p", "declined", "3")
	for i, u := range asked {
		outcome := "completed"
		if i == 0 {
			outcome = "active"
		}
		f.addRequest(t, f.org, "book", "Asked Thrice", "B", "9780141439587", u, "p", outcome, "4")
	}
	for i := 0; i < 3; i++ {
		outcome := "completed"
		if i == 0 {
			outcome = "active"
		}
		f.addRequest(t, f.otherOrg, "book", "Other Org", "C", "9781234567897", f.addUser(t, f.otherOrg), "p", outcome, "1")
	}
	got, err = repo.Popular(t.Context(), f.org, KindEbook, access.Scope{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]bool{}
	for _, b := range got {
		titles[b.Title] = true
	}
	if len(got) != 2 || !titles["Three Readers"] || !titles["Asked Thrice"] {
		t.Fatalf("popular with requests: %+v", got)
	}
	// Audiobook requests do not leak into ebooks.
	if a, err := repo.Popular(t.Context(), f.org, KindAudiobook, access.Scope{}, 10); err != nil || len(a) != 0 {
		t.Errorf("audiobooks: %+v %v", a, err)
	}
	if lim, err := repo.Popular(t.Context(), f.org, KindEbook, access.Scope{}, 1); err != nil || len(lim) != 1 {
		t.Errorf("limit: %+v %v", lim, err)
	}
}

func TestPopularWindows(t *testing.T) {
	f := newDBFixture(t)
	f.addLibrary(t, 930020, f.org, "ebooks")
	f.addLibrary(t, 930021, f.org, "audiobooks")
	f.addItem(t, "old-ebook", "ebook", "Old Ebook", "A", 930020, nil)
	f.addItem(t, "new-ebook", "ebook", "New Ebook", "A", 930020, nil)
	f.addItem(t, "old-audio", "audiobook", "Old Audio", "A", 930021, nil)
	f.addItem(t, "new-audio", "audiobook", "New Audio", "B", 930021, map[string]string{"asin": "B000TEST02"})
	users := make([]int, 3)
	for i := range users {
		users[i] = f.addUser(t, f.org)
	}
	for _, u := range users {
		f.exec(t, `INSERT INTO ebook_reader_progress(user_id,profile_id,content_id,file_id,location,progress,updated_at) VALUES($1,'p','old-ebook',$2,'x',0.1,now()-interval '31 days')`, u, f.files["old-ebook"])
		f.exec(t, `INSERT INTO ebook_reader_progress(user_id,profile_id,content_id,file_id,location,progress,updated_at) VALUES($1,'p','new-ebook',$2,'x',0.1,now()-interval '29 days')`, u, f.files["new-ebook"])
		f.exec(t, `INSERT INTO user_watch_progress(user_id,profile_id,media_item_id,updated_at) VALUES($1,'p','old-audio',now()-interval '31 days')`, u)
		f.exec(t, `INSERT INTO user_watch_progress(user_id,profile_id,media_item_id,updated_at) VALUES($1,'p','new-audio',now()-interval '1 day')`, u)
		f.addRequest(t, f.org, "book", "Old Ask", "A", "9780306406157", u, "p", "completed", "91")
		f.addRequest(t, f.org, "book", "Fresh Ask", "A", "9780141439587", u, "p", "completed", "89")
	}
	repo := NewPopularRepo(f.pool)
	eb, err := repo.Popular(t.Context(), f.org, KindEbook, access.Scope{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]bool{}
	for _, b := range eb {
		titles[b.Title] = true
	}
	if len(eb) != 2 || !titles["New Ebook"] || !titles["Fresh Ask"] {
		t.Fatalf("ebooks: %+v", eb)
	}
	au, err := repo.Popular(t.Context(), f.org, KindAudiobook, access.Scope{}, 10)
	if err != nil || len(au) != 1 || au[0].Title != "New Audio" || au[0].LibraryItemID != "new-audio" || au[0].ASIN != "B000TEST02" {
		t.Fatalf("audiobooks: %+v %v", au, err)
	}
}

func TestPopularHonorsMaturityAndFiles(t *testing.T) {
	f := newDBFixture(t)
	f.addLibrary(t, 930030, f.org, "ebooks")
	f.addLibrary(t, 930031, f.org, "ebooks")
	f.addItem(t, "kid", "ebook", "Kid Read", "A", 930030, nil)
	f.exec(t, `UPDATE media_items SET content_rating_age=7 WHERE content_id='kid'`)
	f.addItem(t, "adult", "ebook", "Adult Read", "A", 930030, nil)
	f.exec(t, `UPDATE media_items SET content_rating_age=18 WHERE content_id='adult'`)
	f.addItem(t, "two-libs", "ebook", "Two Libs", "A", 930030, nil)
	f.exec(t, `INSERT INTO media_item_libraries(content_id,media_folder_id) VALUES('two-libs',930031)`)
	f.addItem(t, "gone", "ebook", "Gone Read", "A", 930030, nil)
	f.exec(t, `UPDATE media_files SET missing_since=now() WHERE content_id='gone'`)
	for i := 0; i < 3; i++ {
		u := f.addUser(t, f.org)
		for _, id := range []string{"kid", "adult", "two-libs", "gone"} {
			f.exec(t, `INSERT INTO ebook_reader_progress(user_id,profile_id,content_id,file_id,location,progress) VALUES($1,'p',$2,$3,'x',0.1)`, u, id, f.files[id])
		}
		f.addRequest(t, f.org, "book", "Asked Title", "B", "9780306406157", u, "p", map[bool]string{true: "active", false: "completed"}[i == 0], "1")
	}
	repo := NewPopularRepo(f.pool)
	titles := func(scope access.Scope) map[string]bool {
		got, err := repo.Popular(t.Context(), f.org, KindEbook, scope, 10)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]bool{}
		for _, b := range got {
			m[b.Title] = true
		}
		return m
	}
	open := titles(access.Scope{})
	if len(open) != 4 || !open["Kid Read"] || !open["Adult Read"] || !open["Two Libs"] || !open["Asked Title"] {
		t.Errorf("open scope: %v", open)
	}
	kid := access.Scope{DisabledLibraryIDs: []int{930031}}
	kid.MaxContentRating = "PG"
	if got := titles(kid); len(got) != 1 || !got["Kid Read"] {
		t.Errorf("kid scope: %v", got)
	}
}

func TestPopularReadPlans(t *testing.T) {
	f := newDBFixture(t)
	for _, kind := range []Kind{KindEbook, KindAudiobook} {
		progress := `SELECT p.user_id, p.content_id, p.updated_at FROM members m JOIN ebook_reader_progress p ON p.user_id = m.account_id`
		if kind == KindAudiobook {
			progress = `SELECT p.user_id, p.media_item_id AS content_id, p.updated_at FROM members m JOIN user_watch_progress p ON p.user_id = m.account_id`
		}
		guards, args := itemGuards(access.Scope{}, append(baseArgs(Viewer{OrganizationID: f.org}), time.Now().AddDate(0, 0, -30), string(kind)))
		plan := f.explain(t, `WITH`+visibleLibrariesSQL+`,
		 members AS (SELECT account_id FROM organization_memberships WHERE organization_id = $1 AND status = 'active'),
		 reads AS (`+progress+` WHERE p.updated_at > $5)
		 SELECT i.content_id FROM reads rd JOIN media_items i ON i.content_id = rd.content_id AND i.type = $6
		 WHERE true`+guards, args...)
		t.Logf("%s plan:\n%s", kind, plan)
	}
}
