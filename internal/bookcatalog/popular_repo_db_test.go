package bookcatalog

import (
	"testing"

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
	f.exec(t, `INSERT INTO media_files(id,media_folder_id,file_path,content_id) VALUES(930010,930010,'/a.epub','two'),(930011,930010,'/b.epub','three'),(930012,930011,'/c.epub','foreign')`)
	read := func(user int, content string, file int) {
		f.exec(t, `INSERT INTO ebook_reader_progress(user_id,profile_id,content_id,file_id,location,progress) VALUES($1,'p',$2,$3,'x',0.1)`, user, content, file)
	}
	read(readers[0], "two", 930010)
	read(readers[1], "two", 930010)
	for _, u := range readers {
		read(u, "three", 930011)
	}
	// Three accounts of another organization read "foreign": absent here.
	for i := 0; i < 3; i++ {
		read(f.addUser(t, f.otherOrg), "foreign", 930012)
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
	f.addRequest(t, f.org, "book", "Asked Twice", "A", "9780306406157", asked[0], "p", "active", "2")
	f.addRequest(t, f.org, "book", "Asked Twice", "A", "9780306406157", asked[1], "p", "cancelled", "3")
	for i, u := range asked {
		outcome := "active"
		if i > 0 {
			outcome = "declined"
		}
		f.addRequest(t, f.org, "book", "Asked Thrice", "B", "9780141439587", u, "p", outcome, "4")
	}
	for i := 0; i < 3; i++ {
		f.addRequest(t, f.otherOrg, "book", "Other Org", "C", "9781234567897", f.addUser(t, f.otherOrg), "p", map[bool]string{true: "active", false: "declined"}[i == 0], "1")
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
	f.exec(t, `INSERT INTO media_files(id,media_folder_id,file_path,content_id) VALUES(930020,930020,'/o.epub','old-ebook'),(930021,930020,'/n.epub','new-ebook')`)
	users := make([]int, 3)
	for i := range users {
		users[i] = f.addUser(t, f.org)
	}
	for _, u := range users {
		f.exec(t, `INSERT INTO ebook_reader_progress(user_id,profile_id,content_id,file_id,location,progress,updated_at) VALUES($1,'p','old-ebook',930020,'x',0.1,now()-interval '31 days')`, u)
		f.exec(t, `INSERT INTO ebook_reader_progress(user_id,profile_id,content_id,file_id,location,progress,updated_at) VALUES($1,'p','new-ebook',930021,'x',0.1,now()-interval '29 days')`, u)
		f.exec(t, `INSERT INTO user_watch_progress(user_id,profile_id,media_item_id,updated_at) VALUES($1,'p','old-audio',now()-interval '31 days')`, u)
		f.exec(t, `INSERT INTO user_watch_progress(user_id,profile_id,media_item_id,updated_at) VALUES($1,'p','new-audio',now()-interval '1 day')`, u)
		f.addRequest(t, f.org, "book", "Old Ask", "A", "9780306406157", u, "p", "cancelled", "91")
		f.addRequest(t, f.org, "book", "Fresh Ask", "A", "9780141439587", u, "p", "cancelled", "89")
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
