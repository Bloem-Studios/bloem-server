package bookcatalog

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/database"
	"github.com/Silo-Server/silo-server/migrations"
)

// dbFixture is a migrated database with the default organization and a second one.
type dbFixture struct {
	pool     *pgxpool.Pool
	org      uuid.UUID
	otherOrg uuid.UUID
	seq      int
	files    map[string]int
}

func newDBFixture(t *testing.T) *dbFixture {
	t.Helper()
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("SILO_REQUIRE_TEST_DATABASE") == "1" {
			t.Fatal("SILO_TEST_DATABASE_URL required")
		}
		t.Skip("SILO_TEST_DATABASE_URL not set")
	}
	name := "bloem_bookcatalog_test_" + fmt.Sprintf("%x", uuid.New())[:12]
	admin, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = admin.Exec(t.Context(), "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname=$1`, name)
		_, err := admin.Exec(context.Background(), "DROP DATABASE "+pgx.Identifier{name}.Sanitize())
		admin.Close()
		if err != nil {
			t.Error(err)
		}
	})
	if err = database.RunMigrations(t.Context(), pool, migrations.BloemFS, "sql"); err != nil {
		t.Fatal(err)
	}
	f := &dbFixture{pool: pool, files: map[string]int{}}
	if err = pool.QueryRow(t.Context(), `SELECT id FROM organizations WHERE is_default`).Scan(&f.org); err != nil {
		t.Fatal(err)
	}
	f.otherOrg = f.addOrg(t)
	return f
}

func (f *dbFixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

func (f *dbFixture) addUser(t *testing.T, org uuid.UUID) int {
	t.Helper()
	f.seq++
	var id int
	name := fmt.Sprintf("user%d", f.seq)
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO users(username,email,password_hash,role) VALUES($1::text,$1::text||'@example.test','x','user') RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO organization_memberships(organization_id,account_id,status,legacy_role) VALUES($1,$2,'active','user')`, org, id)
	return id
}

func (f *dbFixture) addOrg(t *testing.T) uuid.UUID {
	t.Helper()
	owner := f.addUserNoOrg(t)
	var org uuid.UUID
	f.seq++
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO organizations(slug,name,status,owner_account_id) VALUES($1,'Other','active',$2) RETURNING id`, fmt.Sprintf("other%d", f.seq), owner).Scan(&org); err != nil {
		t.Fatal(err)
	}
	return org
}

func (f *dbFixture) addUserNoOrg(t *testing.T) int {
	t.Helper()
	f.seq++
	var id int
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO users(username,email,password_hash,role) VALUES($1::text,$1::text||'@example.test','x','user') RETURNING id`, fmt.Sprintf("owner%d", f.seq)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// addLibrary creates a folder owned by the organization.
func (f *dbFixture) addLibrary(t *testing.T, id int, org uuid.UUID, typ string) {
	t.Helper()
	var owner uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `SELECT id FROM resource_owners WHERE organization_id=$1`, org).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO media_folders(id,name,type,owner_id) VALUES($1,$2,$3,$4)`, id, fmt.Sprintf("lib%d", id), typ, owner)
}

// addItem inserts a catalog item in a library, with an author and identifiers.
func (f *dbFixture) addItem(t *testing.T, contentID, typ, title, author string, folder int, ids map[string]string) {
	t.Helper()
	f.exec(t, `INSERT INTO media_items(content_id,type,title) VALUES($1,$2,$3)`, contentID, typ, title)
	f.exec(t, `INSERT INTO media_item_libraries(content_id,media_folder_id) VALUES($1,$2)`, contentID, folder)
	f.seq++
	f.files[contentID] = 940000 + f.seq
	f.exec(t, `INSERT INTO media_files(id,media_folder_id,file_path,content_id) VALUES($1,$2,$3,$4)`, f.files[contentID], folder, "/"+contentID+".bin", contentID)
	for provider, value := range ids {
		f.exec(t, `INSERT INTO media_item_provider_ids(content_id,item_type,provider,provider_id) VALUES($1,$2,$3,$4)`, contentID, typ, provider, value)
	}
	if author != "" {
		var person int64
		if err := f.pool.QueryRow(t.Context(), `INSERT INTO people(id,name) VALUES((SELECT COALESCE(max(id),0)+1 FROM people),$1) RETURNING id`, author).Scan(&person); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `INSERT INTO item_people(id,content_id,person_id,kind,sort_order) VALUES((SELECT COALESCE(max(id),0)+1 FROM item_people),$1,$2,7,0)`, contentID, person)
	}
}

// addRequest inserts a request row. mediaType is "book" or "audiobook".
func (f *dbFixture) addRequest(t *testing.T, org uuid.UUID, mediaType, title, author, isbn string, user int, profile, outcome, ageDays string) {
	t.Helper()
	status := "pending"
	if outcome == "completed" {
		// Fulfilled requests still count as asked; they do not collide on the open-identity index.
		status, outcome = "completed", "active"
	}
	identity := "title:" + title
	if isbn != "" {
		identity = "isbn:" + isbn
	}
	f.exec(t, `INSERT INTO bloem_book_requests(id,organization_id,media_type,identity_key,title,author,isbn,status,outcome,requested_by_user_id,requested_by_profile_id,client_key,request_digest,created_at)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'fixture', now() - ($13 || ' days')::interval)`,
		uuid.New(), org, mediaType, identity, title, author, isbn, status, outcome, user, profile, uuid.NewString(), ageDays)
}

func (f *dbFixture) viewer(user int, org uuid.UUID, scope access.Scope) Viewer {
	return Viewer{UserID: user, ProfileID: "p", OrganizationID: org, Scope: scope}
}

func TestMarksInLibraryOnlyAccessibleLibraries(t *testing.T) {
	f := newDBFixture(t)
	f.addLibrary(t, 930001, f.org, "ebooks")
	f.addLibrary(t, 930002, f.org, "ebooks")
	f.addItem(t, "by-isbn", "ebook", "Dune", "Frank Herbert", 930001, map[string]string{"isbn": "9780441013593"})
	f.addItem(t, "hidden", "ebook", "Emma", "Jane Austen", 930002, map[string]string{"isbn": "9780141439587"})
	f.addItem(t, "by-title", "ebook", "The Hobbit: There and Back Again", "J. R. R. Tolkien", 930001, nil)
	f.addItem(t, "audio", "audiobook", "Neuromancer", "William Gibson", 930001, map[string]string{"asin": "B000TEST01"})
	user := f.addUser(t, f.org)
	repo := NewMarkRepo(f.pool)
	books := []Book{
		{Title: "Dune", Authors: []string{"Frank Herbert"}, ISBNs: []string{"9780441013593"}},
		{Title: "Emma", Authors: []string{"Jane Austen"}, ISBNs: []string{"9780141439587"}},
		{Title: "Hobbit", Authors: []string{"Someone Else"}},
		{Title: "The Hobbit", Authors: []string{"JRR Tolkien"}},
		{Title: "Neuromancer", ASIN: "b000test01"},
		{Title: "Unknown", Authors: []string{"Nobody"}, ISBNs: []string{"9780306406157"}},
	}
	scope := access.Scope{AllowedLibraryIDs: []int{930001}, LibrariesRestricted: true}
	got, err := repo.Marks(t.Context(), f.viewer(user, f.org, scope), KindEbook, books)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(books) {
		t.Fatalf("got %d marks for %d books", len(got), len(books))
	}
	want := []struct {
		in bool
		id string
	}{{true, "by-isbn"}, {false, ""}, {false, ""}, {true, "by-title"}, {false, ""}, {false, ""}}
	for i, w := range want {
		if got[i].InLibrary != w.in || got[i].LibraryItemID != w.id {
			t.Errorf("book %d (%s): %+v, want in=%v id=%q", i, books[i].Title, got[i], w.in, w.id)
		}
	}
	// ISBN-10 form of a stored ISBN-13 matches too.
	ten, err := repo.Marks(t.Context(), f.viewer(user, f.org, scope), KindEbook, []Book{{Title: "x", ISBNs: []string{"0441013597"}}})
	if err != nil || !ten[0].InLibrary {
		t.Errorf("isbn-10: %+v %v", ten, err)
	}
	// An unrestricted scope sees the second library; a disabled library hides it again.
	all, err := repo.Marks(t.Context(), f.viewer(user, f.org, access.Scope{}), KindEbook, books[1:2])
	if err != nil || !all[0].InLibrary || all[0].LibraryItemID != "hidden" {
		t.Errorf("unrestricted: %+v %v", all, err)
	}
	off, err := repo.Marks(t.Context(), f.viewer(user, f.org, access.Scope{DisabledLibraryIDs: []int{930002}}), KindEbook, books[1:2])
	if err != nil || off[0].InLibrary {
		t.Errorf("disabled: %+v %v", off, err)
	}
	// Another organization never sees this organization's libraries.
	other := f.addUser(t, f.otherOrg)
	foreign, err := repo.Marks(t.Context(), f.viewer(other, f.otherOrg, access.Scope{}), KindEbook, books[:1])
	if err != nil || foreign[0].InLibrary {
		t.Errorf("other org: %+v %v", foreign, err)
	}
	// Kind matters: the audiobook is not an ebook, and is found as an audiobook.
	audio, err := repo.Marks(t.Context(), f.viewer(user, f.org, scope), KindAudiobook, books[4:5])
	if err != nil || !audio[0].InLibrary || audio[0].LibraryItemID != "audio" {
		t.Errorf("audiobook: %+v %v", audio, err)
	}
}

func TestMarksRequestedHereNeverNamesRequester(t *testing.T) {
	f := newDBFixture(t)
	asker, viewer, stranger := f.addUser(t, f.org), f.addUser(t, f.org), f.addUser(t, f.otherOrg)
	f.addRequest(t, f.org, "book", "Dune", "Frank Herbert", "9780441013593", asker, "p", "active", "1")
	f.addRequest(t, f.org, "book", "Cancelled", "A", "9780141439587", asker, "p", "cancelled", "1")
	f.addRequest(t, f.org, "audiobook", "Audio Only", "B", "", asker, "p", "active", "1")
	f.addRequest(t, f.otherOrg, "book", "Other", "C", "9780306406157", stranger, "p", "active", "1")
	repo := NewMarkRepo(f.pool)
	books := []Book{
		{Title: "Dune", ISBNs: []string{"9780441013593"}},
		{Title: "Cancelled", ISBNs: []string{"9780141439587"}},
		{Title: "Other", ISBNs: []string{"9780306406157"}},
	}
	got, err := repo.Marks(t.Context(), f.viewer(viewer, f.org, access.Scope{}), KindEbook, books)
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].RequestedHere || got[0].RequestedByYou {
		t.Errorf("another account's request: %+v", got[0])
	}
	if got[1].RequestedHere || got[2].RequestedHere {
		t.Errorf("cancelled or other-org request marked: %+v %+v", got[1], got[2])
	}
	// Title and author match for a request without identifiers, in its own kind only.
	tb := []Book{{Title: "Audio Only", Authors: []string{"B"}}}
	a, err := repo.Marks(t.Context(), f.viewer(viewer, f.org, access.Scope{}), KindAudiobook, tb)
	if err != nil || !a[0].RequestedHere {
		t.Errorf("audiobook title match: %+v %v", a, err)
	}
	e, err := repo.Marks(t.Context(), f.viewer(viewer, f.org, access.Scope{}), KindEbook, tb)
	if err != nil || e[0].RequestedHere {
		t.Errorf("audiobook request marked an ebook: %+v %v", e, err)
	}
}

// A request filed with an ISBN still marks the same book found without that
// ISBN (another edition, or a source that gives none) by title and author.
func TestMarksRequestedHereTitleAuthorWithIdentifier(t *testing.T) {
	f := newDBFixture(t)
	asker, viewer := f.addUser(t, f.org), f.addUser(t, f.org)
	f.addRequest(t, f.org, "book", "Mistborn: The Final Empire", "Brandon Sanderson", "9780765311788", asker, "p", "active", "1")
	repo := NewMarkRepo(f.pool)
	books := []Book{
		{Title: "Mistborn: The Final Empire", Authors: []string{"Brandon Sanderson"}},
		{Title: "Mistborn: The Final Empire", Authors: []string{"Brandon Sanderson"}, ISBNs: []string{"9781938570599"}},
		{Title: "Mistborn: The Final Empire", Authors: []string{"Someone Else"}},
		{Title: "The Well of Ascension", Authors: []string{"Brandon Sanderson"}},
	}
	got, err := repo.Marks(t.Context(), f.viewer(viewer, f.org, access.Scope{}), KindEbook, books)
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].RequestedHere || !got[1].RequestedHere {
		t.Errorf("title and author not matched: %+v %+v", got[0], got[1])
	}
	if got[2].RequestedHere || got[3].RequestedHere {
		t.Errorf("different author or title marked: %+v %+v", got[2], got[3])
	}
}

func TestMarksRequestedByYou(t *testing.T) {
	f := newDBFixture(t)
	me, other := f.addUser(t, f.org), f.addUser(t, f.org)
	f.addRequest(t, f.org, "book", "Mine", "A", "9780441013593", me, "p", "active", "1")
	f.addRequest(t, f.org, "book", "Theirs", "B", "9780141439587", other, "p", "active", "1")
	repo := NewMarkRepo(f.pool)
	books := []Book{{Title: "Mine", ISBNs: []string{"9780441013593"}}, {Title: "Theirs", ISBNs: []string{"9780141439587"}}}
	got, err := repo.Marks(t.Context(), f.viewer(me, f.org, access.Scope{}), KindEbook, books)
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].RequestedHere || !got[0].RequestedByYou {
		t.Errorf("own request: %+v", got[0])
	}
	if !got[1].RequestedHere || got[1].RequestedByYou {
		t.Errorf("other's request: %+v", got[1])
	}
	// Another profile of the same account is not "you".
	v := f.viewer(me, f.org, access.Scope{})
	v.ProfileID = "sibling"
	sib, err := repo.Marks(t.Context(), v, KindEbook, books[:1])
	if err != nil || !sib[0].RequestedHere || sib[0].RequestedByYou {
		t.Errorf("sibling profile: %+v %v", sib, err)
	}
}

func TestMarksHideDisabledAndMaturityAndDeadFiles(t *testing.T) {
	f := newDBFixture(t)
	f.addLibrary(t, 930041, f.org, "ebooks")
	f.addLibrary(t, 930042, f.org, "ebooks")
	user := f.addUser(t, f.org)
	// In an allowed and a disabled library at once: hidden.
	f.addItem(t, "two-libs", "ebook", "Shared Shelf", "A", 930041, map[string]string{"isbn": "9780441013593"})
	f.exec(t, `INSERT INTO media_item_libraries(content_id,media_folder_id) VALUES('two-libs',930042)`)
	f.addItem(t, "adult", "ebook", "Adult Tale", "B", 930041, map[string]string{"isbn": "9780141439587"})
	f.exec(t, `UPDATE media_items SET content_rating_age=18 WHERE content_id='adult'`)
	f.addItem(t, "kid", "ebook", "Kid Tale", "C", 930041, map[string]string{"isbn": "9780306406157"})
	f.exec(t, `UPDATE media_items SET content_rating_age=7 WHERE content_id='kid'`)
	f.addItem(t, "unrated", "ebook", "Unrated Tale", "D", 930041, map[string]string{"isbn": "9781234567897"})
	f.addItem(t, "gone", "ebook", "Gone Tale", "E", 930041, map[string]string{"isbn": "9780596520687"})
	f.exec(t, `UPDATE media_files SET missing_since=now() WHERE content_id='gone'`)
	repo := NewMarkRepo(f.pool)
	books := []Book{
		{Title: "Shared Shelf", Authors: []string{"A"}, ISBNs: []string{"9780441013593"}},
		{Title: "Adult Tale", Authors: []string{"B"}, ISBNs: []string{"9780141439587"}},
		{Title: "Kid Tale", Authors: []string{"C"}, ISBNs: []string{"9780306406157"}},
		{Title: "Unrated Tale", Authors: []string{"D"}, ISBNs: []string{"9781234567897"}},
		{Title: "Gone Tale", Authors: []string{"E"}, ISBNs: []string{"9780596520687"}},
	}
	titleOnly := make([]Book, len(books))
	for i, b := range books {
		titleOnly[i] = Book{Title: b.Title, Authors: b.Authors}
	}
	kidScope := access.Scope{DisabledLibraryIDs: []int{930042}}
	kidScope.MaxContentRating = "PG"
	for name, in := range map[string][]Book{"identifier": books, "title": titleOnly} {
		got, err := repo.Marks(t.Context(), f.viewer(user, f.org, kidScope), KindEbook, in)
		if err != nil {
			t.Fatal(err)
		}
		want := []bool{false, false, true, false, false}
		for i, w := range want {
			if got[i].InLibrary != w {
				t.Errorf("%s: %s in=%v want %v", name, in[i].Title, got[i].InLibrary, w)
			}
		}
	}
	// Without a ceiling or disabled library the first and adult items show; a dead file never does.
	open, err := repo.Marks(t.Context(), f.viewer(user, f.org, access.Scope{}), KindEbook, books)
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range []bool{true, true, true, true, false} {
		if open[i].InLibrary != w {
			t.Errorf("open scope: %s in=%v want %v", books[i].Title, open[i].InLibrary, w)
		}
	}
}

func TestMarksCommonWordDoesNotStarveBatch(t *testing.T) {
	f := newDBFixture(t)
	f.addLibrary(t, 930051, f.org, "ebooks")
	user := f.addUser(t, f.org)
	for i := 0; i < perPatternCandidates+20; i++ {
		f.addItem(t, fmt.Sprintf("aa-%03d", i), "ebook", fmt.Sprintf("Old Man %d", i), "X", 930051, nil)
	}
	f.addItem(t, "zz-target", "ebook", "Zebra Crossing", "Y", 930051, nil)
	got, err := NewMarkRepo(f.pool).Marks(t.Context(), f.viewer(user, f.org, access.Scope{}), KindEbook,
		[]Book{{Title: "The Old Man", Authors: []string{"Z"}}, {Title: "Zebra Crossing", Authors: []string{"Y"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !got[1].InLibrary || got[1].LibraryItemID != "zz-target" {
		t.Errorf("second book starved by the first: %+v", got[1])
	}
}

// explain returns the plan of a query with sequential scans discouraged, so a
// lookup that cannot use its index shows a scan anyway.
func (f *dbFixture) explain(t *testing.T, q string, args ...any) string {
	t.Helper()
	return f.runExplain(t, "SET enable_seqscan = off", "EXPLAIN "+q, args...)
}

// explainAnalyze runs the query for real at default planner settings.
func (f *dbFixture) explainAnalyze(t *testing.T, q string, args ...any) string {
	t.Helper()
	return f.runExplain(t, "", "EXPLAIN (ANALYZE, BUFFERS OFF) "+q, args...)
}

func (f *dbFixture) runExplain(t *testing.T, setup, q string, args ...any) string {
	t.Helper()
	conn, err := f.pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if setup != "" {
		if _, err = conn.Exec(t.Context(), setup); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := conn.Query(t.Context(), q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan.String()
}

func TestMarksIdentifierLookupsUseIndexes(t *testing.T) {
	f := newDBFixture(t)
	for kind, index := range map[Kind]string{KindEbook: "bloem_ebook_isbn_idx", KindAudiobook: "bloem_audiobook_identifiers_idx"} {
		v := f.viewer(1, f.org, access.Scope{})
		guards, args := itemGuards(v.Scope, append(baseArgs(v), []string{"9780441013593", "B000TEST01"}))
		plan := f.explain(t, `WITH`+visibleLibrariesSQL+`,`+identSQL(kind)+`
		 SELECT hit.content_id, hit.ident FROM hit JOIN media_items i ON i.content_id = hit.content_id
		 WHERE true`+guards, args...)
		t.Logf("%s plan:\n%s", kind, plan)
		if !strings.Contains(plan, index) || strings.Contains(plan, "Seq Scan on media_item_provider_ids") {
			t.Errorf("%s lookup does not use %s:\n%s", kind, index, plan)
		}
	}
}
