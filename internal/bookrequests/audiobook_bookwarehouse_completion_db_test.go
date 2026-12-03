package bookrequests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/nativestorage"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

// bookwarehouseAudioLibrary is an audiobook library reading from a
// Bookwarehouse storage source.
type bookwarehouseAudioLibrary struct {
	folder   int
	source   storagesource.SourceConfig
	location uuid.UUID
	root     uuid.UUID
}

func bookwarehouseAudioLibraryFixture(t *testing.T, pool *pgxpool.Pool, name string) bookwarehouseAudioLibrary {
	t.Helper()
	var owner uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT bloem_platform_resource_owner_id()`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	var installation int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO bloem_storage_installations(plugin_id,version,install_path,owner_id) VALUES($1,'1','/fixture',$2) RETURNING installation_id`, StorageRequestPluginID, owner).Scan(&installation); err != nil {
		t.Fatal(err)
	}
	source, err := storagesource.NewRepository(pool).CreateSource(t.Context(), storagesource.SourceConfig{OwnerID: owner, InstallationID: &installation, PluginID: StorageRequestPluginID, ProviderSourceID: "audiobooks", RootEntryID: "root", ConfigurationRevision: 1, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	n := bookwarehouseAudioLibrary{source: source}
	locations := nativestorage.NewLibraryLocations(pool)
	locations.SetNativeAudioReady(true)
	folder, err := catalog.NewFolderRepository(pool).Create(t.Context(), catalog.CreateFolderInput{Type: "audiobooks", Name: name, AttachStorage: func(ctx context.Context, tx pgx.Tx, id int) error {
		return locations.AttachTx(ctx, tx, source.Key, id)
	}})
	if err != nil {
		t.Fatal(err)
	}
	n.folder = folder.ID
	if err = pool.QueryRow(t.Context(), `SELECT id FROM library_storage_locations WHERE folder_id=$1`, n.folder).Scan(&n.location); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(t.Context(), `SELECT id FROM bloem_storage_selected_roots WHERE location_id=$1 LIMIT 1`, n.location).Scan(&n.root); errors.Is(err, pgx.ErrNoRows) {
		n.root = uuid.New()
		bookSQL(t, pool, `INSERT INTO bloem_storage_selected_roots(id,location_id,directory_id,name,logical_path) VALUES($1,$2,'root','','')`, n.root, n.location)
	} else if err != nil {
		t.Fatal(err)
	}
	return n
}

// bookwarehouseAudioIntegration adds a Bookwarehouse requests plugin
// connection on its audiobooks capability, with a URL and key as the setup
// saves them.
func bookwarehouseAudioIntegration(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var owner uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT bloem_platform_resource_owner_id()`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	var install int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO plugin_installations(plugin_id,version,install_path,owner_id) VALUES($1,'1','/fixture',$2)
 ON CONFLICT (plugin_id) WHERE kind='plugin' DO UPDATE SET version=plugin_installations.version RETURNING id`, EbookRequestPluginID, owner).Scan(&install); err != nil {
		t.Fatal(err)
	}
	bookSQL(t, pool, `INSERT INTO plugin_capabilities(plugin_installation_id,capability_type,capability_id) VALUES($1,'request_router.v1',$2) ON CONFLICT DO NOTHING`, install, AudiobookBookwarehouseCapabilityID)
	id := strconv.FormatInt(install*1000000+9, 10)
	bookSQL(t, pool, `INSERT INTO request_integrations(id,name,enabled,base_url,api_key_ref,installation_id,capability_id,supported_media_types,plugin_config) VALUES($1,'Bookwarehouse audiobooks',true,'https://backend.example','fixture-key',$2,$3,ARRAY['audiobook'],'{}')`, id, install, AudiobookBookwarehouseCapabilityID)
	return id
}

// publishTrack publishes one audiobook track the storage plugin names
// "audio/<audiobook>/<file>", the way native audio ingestion records it.
func (n bookwarehouseAudioLibrary) publishTrack(t *testing.T, pool *pgxpool.Pool, content, audiobook string, file int, configurationRevision int64) {
	t.Helper()
	entry := "audio/" + audiobook + "/" + strconv.Itoa(file)
	path, err := storagesource.CatalogLocation(n.location, entry)
	if err != nil {
		t.Fatal(err)
	}
	bookSQL(t, pool, `INSERT INTO media_items(content_id,type,title) VALUES($1,'audiobook','Synthetic Saga') ON CONFLICT DO NOTHING`, content)
	var id int64
	if err = pool.QueryRow(t.Context(), `INSERT INTO media_files(media_folder_id,file_path,content_id) VALUES($1,$2,$3) RETURNING id`, n.folder, path, content).Scan(&id); err != nil {
		t.Fatal(err)
	}
	bookSQL(t, pool, `INSERT INTO bloem_storage_file_refs(media_file_id,location_id,entry_id,revision,logical_path,configuration_revision) VALUES($1,$2,$3,'r1',$3,$4)`, id, n.location, entry, configurationRevision)
	bookSQL(t, pool, `INSERT INTO bloem_storage_file_roots(location_id,media_file_id,root_id) VALUES($1,$2,$3)`, n.location, id, n.root)
}

// publishBook publishes an audiobook with its title and credited authors,
// under the Bookwarehouse audiobook id "book-<content>".
func (n bookwarehouseAudioLibrary) publishBook(t *testing.T, pool *pgxpool.Pool, content, title string, authors ...string) {
	t.Helper()
	n.publishBookAt(t, pool, content, title, 1, authors...)
}

func (n bookwarehouseAudioLibrary) publishBookAt(t *testing.T, pool *pgxpool.Pool, content, title string, configurationRevision int64, authors ...string) {
	t.Helper()
	bookSQL(t, pool, `INSERT INTO media_items(content_id,type,title) VALUES($1,'audiobook',$2)`, content, title)
	for i, author := range authors {
		bookSQL(t, pool, `INSERT INTO people(id,name) SELECT COALESCE(max(id),0)+1,$1 FROM people`, author)
		bookSQL(t, pool, `INSERT INTO item_people(id,content_id,person_id,kind,sort_order) SELECT COALESCE((SELECT max(id) FROM item_people),0)+1,$1,(SELECT max(id) FROM people),7,$2`, content, i)
	}
	n.publishTrack(t, pool, content, "book-"+content, 1, configurationRevision)
}

// abiplayerReceipt is the Bookwarehouse plugin's receipt for a request placed
// with Bookwarehouse's abiplayer route.
func abiplayerReceipt(in AudiobookDispatchInput) Receipt {
	raw, _ := json.Marshal(AudiobookReceipt{Kind: "qbittorrent", ID: "cccccccccccccccccccccccccccccccccccccccc", RequestID: in.SubmissionID, Attempt: in.Attempt, Client: "0123456789abcdef", Confirmed: true, Sel: "Requested Book by Requested Author", TorrentID: "4711", NormTitle: "requested book", NormAuthor: "requested author"})
	return Receipt{ExternalID: "abr1." + base64.RawURLEncoding.EncodeToString(raw), Status: "downloading"}
}

// bookwarehouseAudiobookEnv binds a Bookwarehouse audiobook connection to a
// Bookwarehouse audiobook library, as the setup does.
func bookwarehouseAudiobookEnv(t *testing.T) (*audiobookEnv, bookwarehouseAudioLibrary, bookwarehouseAudioLibrary) {
	t.Helper()
	_, v, pool := databaseFixture(t)
	env := &audiobookEnv{v: v, pool: pool, fake: &audiobookFake{}, notices: &audiobookNoticeSpy{}}
	env.s = NewService(pool, env.notices)
	env.s.SetAudiobookFulfillment(env.fake)
	env.admin = v
	env.admin.Admin = true
	audio := bookwarehouseAudioLibraryFixture(t, pool, "Audio books")
	other := bookwarehouseAudioLibraryFixture(t, pool, "Other audio")
	id := bookwarehouseAudioIntegration(t, pool)
	if _, err := env.s.SetAudiobookIntegrationLibrary(t.Context(), env.admin, id, audio.folder, nil); err != nil {
		t.Fatal(err)
	}
	env.integration, env.folder = id, audio.folder
	env.fake.fulfill = func(_ context.Context, in AudiobookDispatchInput) (AudiobookOutcome, error) {
		if !in.Integration.Bookwarehouse || len(in.Integration.DownloadRoots) != 0 {
			t.Errorf("dispatched integration %+v", in.Integration)
		}
		out := handedOff(in, "abb:/abss/requested-book/")
		out.Receipt = abiplayerReceipt(in)
		out.ProviderStatus, out.ExternalStatus = "downloading", "downloading"
		return out, nil
	}
	env.fake.check = func(context.Context, AudiobookDispatchInput, Receipt) (AudiobookOutcome, error) {
		return checkOutcome("downloading", "downloading", nil), nil
	}
	return env, audio, other
}

// A Bookwarehouse connection binds only to an audiobook library that reads
// from Bookwarehouse, with no download folders, and lists as Bookwarehouse.
func TestAudiobookBookwarehouseBindingDatabase(t *testing.T) {
	env, audio, _ := bookwarehouseAudiobookEnv(t)
	local := audiobookFolder(t, env.pool, env.v.OrganizationID, "Local audio", "audiobooks", "/library/local")
	if _, err := env.s.SetAudiobookIntegrationLibrary(t.Context(), env.admin, env.integration, local, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bound to a library that does not read from Bookwarehouse: %v", err)
	}
	if _, err := env.s.SetAudiobookIntegrationLibrary(t.Context(), env.admin, env.integration, audio.folder, []string{"/library/audiobooks/requests"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bound with download folders: %v", err)
	}
	list, err := env.s.ListAudiobookIntegrations(t.Context(), env.admin)
	if err != nil || len(list) != 1 || !list[0].Bookwarehouse || !list[0].Ready || list[0].LibraryID != audio.folder || len(list[0].DownloadRoots) != 0 {
		t.Fatalf("listing %+v %v", list, err)
	}
	if ok, err := AudiobookAcquisitionAvailable(t.Context(), env.pool, env.v.OrganizationID); err != nil || !ok {
		t.Fatalf("acquisition available %v %v", ok, err)
	}
	// Without a base URL the connection is not part of the lane.
	bookSQL(t, env.pool, `UPDATE request_integrations SET base_url='' WHERE id=$1`, env.integration)
	if list, err = env.s.ListAudiobookIntegrations(t.Context(), env.admin); err != nil || len(list) != 0 {
		t.Fatalf("connection without URL listed: %+v %v", list, err)
	}
	bookSQL(t, env.pool, `UPDATE request_integrations SET base_url='https://backend.example' WHERE id=$1`, env.integration)
	// The ebook capability is not an audiobook connection.
	bookSQL(t, env.pool, `INSERT INTO plugin_capabilities(plugin_installation_id,capability_type,capability_id) SELECT installation_id,'request_router.v1','bookwarehouse' FROM request_integrations WHERE id=$1 ON CONFLICT DO NOTHING`, env.integration)
	bookSQL(t, env.pool, `UPDATE request_integrations SET capability_id='bookwarehouse' WHERE id=$1`, env.integration)
	if list, err = env.s.ListAudiobookIntegrations(t.Context(), env.admin); err != nil || len(list) != 0 {
		t.Fatalf("ebook capability listed as an audiobook connection: %+v %v", list, err)
	}
}

// A request whose ISBN matches nothing in the ASIN-only library completes
// from the one new library item with its title and author. An item already
// in the library before the request, another author's book of that title, a
// stale storage reference and another library's copy do not complete it, and
// neither does the plugin reporting the download complete with a
// Bookwarehouse audiobook the library does not have yet.
func TestAudiobookBookwarehouseCompletionByTitleDatabase(t *testing.T) {
	env, audio, other := bookwarehouseAudiobookEnv(t)
	audio.publishBook(t, env.pool, "owned-copy", "Project Hail Mary", "Andy Weir")
	bookSQL(t, env.pool, `UPDATE media_items SET created_at=now()-interval '1 day' WHERE content_id='owned-copy'`)

	r := env.approve(t, CreateInput{Title: "Project Hail Mary: A Novel", Author: "Andy Weir", ISBN: "9780306406157"})
	if n := env.reconcile(t); n != 0 {
		t.Fatalf("an item older than the request completed it: %d", n)
	}
	if got := env.get(t, r.ID); got.Status != "approved" || got.Fulfilment != "downloading" {
		t.Fatalf("handed-off state %+v", got)
	}

	audio.publishBook(t, env.pool, "other-author", "Project Hail Mary", "Someone Else")
	audio.publishBook(t, env.pool, "other-title", "Artemis", "Andy Weir")
	audio.publishBook(t, env.pool, "sequel-title", "Project Hail Mary Returns", "Andy Weir")
	audio.publishBookAt(t, env.pool, "stale-copy", "Project Hail Mary", 99, "Andy Weir")
	other.publishBook(t, env.pool, "foreign-copy", "Project Hail Mary", "Andy Weir")
	env.due(t, r.ID)
	if n := env.reconcile(t); n != 0 {
		t.Fatalf("a non-matching item completed the request: %d", n)
	}
	if got := env.get(t, r.ID); got.Status != "approved" || got.Fulfilment != "downloading" {
		t.Fatalf("still downloading %+v", got)
	}

	// The plugin's word alone does not complete it.
	env.fake.check = func(context.Context, AudiobookDispatchInput, Receipt) (AudiobookOutcome, error) {
		return checkOutcome("completed", "verified", &AcquisitionDecision{V: 1, Phase: "verify", Outcome: "verified", AudiobookID: "not-scanned-yet"}), nil
	}
	env.due(t, r.ID)
	if n := env.reconcile(t); n != 0 {
		t.Fatalf("completed on the plugin's word: %d", n)
	}
	if got := env.get(t, r.ID); got.Status != "approved" || got.Fulfilment != "awaiting_library" {
		t.Fatalf("verified download state %+v", got)
	}

	audio.publishBook(t, env.pool, "new-copy", "PROJECT HAIL MARY", "Andy Weir.")
	env.due(t, r.ID)
	if n := env.reconcile(t); n != 1 {
		t.Fatalf("the new library item did not complete the request: %d", n)
	}
	got := env.get(t, r.ID)
	if got.Status != "completed" || got.Fulfilment != "library" || got.LibraryContentID != "new-copy" {
		t.Fatalf("completion %+v", got)
	}
}

// The audiobook the plugin names completes the request even when its title
// differs from the request's, and wins over title matches.
func TestAudiobookBookwarehouseCompletionByAudiobookIDDatabase(t *testing.T) {
	env, audio, _ := bookwarehouseAudiobookEnv(t)
	r := env.approve(t, CreateInput{Title: "Good Omens", Author: "Neil Gaiman", ISBN: "9780306406157"})
	env.reconcile(t)
	audio.publishBook(t, env.pool, "omens-a", "Good Omens", "Neil Gaiman")
	audio.publishBook(t, env.pool, "omens-b", "Good Omens", "Neil Gaiman")
	audio.publishBook(t, env.pool, "named", "Good Omens (Dramatized)", "Terry Pratchett")
	env.fake.check = func(context.Context, AudiobookDispatchInput, Receipt) (AudiobookOutcome, error) {
		return checkOutcome("completed", "verified", &AcquisitionDecision{V: 1, Phase: "verify", Outcome: "verified", AudiobookID: "book-named"}), nil
	}
	env.due(t, r.ID)
	if n := env.reconcile(t); n != 1 {
		t.Fatalf("the named audiobook did not complete the request: %d", n)
	}
	if got := env.get(t, r.ID); got.Status != "completed" || got.LibraryContentID != "named" {
		t.Fatalf("completion %+v", got)
	}
}

// While the download is still running, a match on the next pass completes the
// request without the plugin reporting it finished.
func TestAudiobookBookwarehouseTitleMatchWhileDownloadingDatabase(t *testing.T) {
	env, audio, _ := bookwarehouseAudiobookEnv(t)
	r := env.approve(t, CreateInput{Title: "Les Miserables", Author: "Victor Hugo & Isabel Hapgood", ISBN: "9780306406157"})
	env.reconcile(t)
	audio.publishBook(t, env.pool, "hugo", "Les Misérables - Unabridged", "Isabel Hapgood", "Víctor Hugo")
	env.due(t, r.ID)
	if n := env.reconcile(t); n != 1 {
		t.Fatalf("matching item did not complete a downloading request: %d", n)
	}
	if got := env.get(t, r.ID); got.Status != "completed" || got.LibraryContentID != "hugo" {
		t.Fatalf("completion %+v", got)
	}
}

// Two new items with the request's title and author go to an administrator.
func TestAudiobookBookwarehouseTitleMatchesGoToReviewDatabase(t *testing.T) {
	env, audio, _ := bookwarehouseAudiobookEnv(t)
	r := env.approve(t, CreateInput{Title: "Good Omens", Author: "Neil Gaiman", ISBN: "9780306406157"})
	env.reconcile(t)
	audio.publishBook(t, env.pool, "omens-a", "Good Omens", "Terry Pratchett", "Neil Gaiman")
	audio.publishBook(t, env.pool, "omens-b", "Good Omens: The Nice and Accurate Prophecies", "Neil Gaiman")
	env.due(t, r.ID)
	if n := env.reconcile(t); n != 0 {
		t.Fatalf("an ambiguous title match completed the request: %d", n)
	}
	got := env.get(t, r.ID)
	if got.Status != "approved" || got.Fulfilment != "review" {
		t.Fatalf("ambiguous match state %+v", got)
	}
	row := env.row(t, r.ID)
	if row.providerStatus != "review" || row.reviewKind != "verification" {
		t.Fatalf("ambiguous match dispatch %+v", row)
	}
	var issues int
	if err := env.pool.QueryRow(t.Context(), `SELECT count(*) FROM bloem_audiobook_request_decisions WHERE request_id=$1 AND phase='verify' AND outcome='review' AND envelope->'issues' ? 'multiple_items'`, r.ID).Scan(&issues); err != nil || issues != 1 {
		t.Fatalf("multiple-items review decisions %d %v", issues, err)
	}
	if notices := env.notices.attentions(); len(notices) != 1 {
		t.Fatalf("review attention %+v", notices)
	}
}

// A download the plugin holds for review is not completed by a title match.
func TestAudiobookBookwarehouseTitleMatchRespectsPluginReviewDatabase(t *testing.T) {
	env, audio, _ := bookwarehouseAudiobookEnv(t)
	r := env.approve(t, CreateInput{Title: "The Hobbit", Author: "J. R. R. Tolkien", ISBN: "9780306406157"})
	env.reconcile(t)
	audio.publishBook(t, env.pool, "hobbit", "The Hobbit", "J.R.R. Tolkien")
	env.fake.check = func(context.Context, AudiobookDispatchInput, Receipt) (AudiobookOutcome, error) {
		return checkOutcome("review", "review", &AcquisitionDecision{V: 1, Phase: "verify", Outcome: "review", Issues: []string{"multiple_items"}}), nil
	}
	env.due(t, r.ID)
	if n := env.reconcile(t); n != 0 {
		t.Fatalf("a title match completed a request held for review: %d", n)
	}
	if got := env.get(t, r.ID); got.Status != "approved" || got.Fulfilment != "review" {
		t.Fatalf("review state %+v", got)
	}
}
