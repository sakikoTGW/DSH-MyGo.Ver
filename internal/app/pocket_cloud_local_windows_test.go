//go:build windows

package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// All writes in these tests are confined to a temporary, synthetic database.
func pocketTestCloudCache(t *testing.T, extraSQL ...string) string {
	t.Helper()
	base := filepath.Join(t.TempDir(), "账户 #1")
	t.Setenv("LOCALAPPDATA", base)
	dir := filepath.Join(base, "Netease", "CloudMusic", "Library")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "webdb.dat")
	api, err := pocketWinSQLite()
	if err != nil {
		t.Fatal(err)
	}
	exec, err := api.lib.FindProc("sqlite3_exec")
	if err != nil {
		t.Fatal(err)
	}
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	var db uintptr
	rc, _, _ := api.open.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db)), 2|4, 0)
	if db != 0 {
		defer api.close.Call(db)
	}
	if rc != 0 || db == 0 {
		t.Fatalf("create fixture: sqlite error %d", rc)
	}
	sql, err := syscall.BytePtrFromString(`
CREATE TABLE requestCache(id text primary key,jsonStr text);
CREATE TABLE playlistTrackIds(id text primary key,jsonStr text);
CREATE TABLE dbTrack(id text primary key,jsonStr text);
INSERT INTO requestCache VALUES
 ('{"url":"/eapi/user/playlist","uid":"111"}-1',json_object('cache','{"code":200,"playlist":[{"userId":111,"specialType":5,"subscribed":false,"id":100,"name":"旧歌单","trackCount":9}]}')),
 ('{"url":"/eapi/user/playlist","uid":"333"}-2',json_object('cache','{"code":200,"playlist":[{"userId":333,"specialType":5,"subscribed":false,"id":103,"name":"未完整的歌单","trackCount":1}]}')),
 ('{"url":"/eapi/user/playlist","uid":"111"}-3',json_object('cache','{"code":200,"playlist":[
   {"userId":111,"specialType":5,"subscribed":false,"id":101,"name":"我的喜欢","creator":{"nickname":"测试","avatarUrl":"http://p1.music.126.net/abcdefghijklmnopqrstuv==/123.jpg"},"trackCount":2,"coverImgUrl":"file:///test.jpg"},
   {"userId":222,"id":102,"name":"收藏的歌单","trackCount":1,"coverImgUrl":"https://p2.music.126.net/abcdefghijklmnopqrstuv==/456.jpg?param=400y400"},
   {"userId":222,"id":102,"name":"重复","trackCount":1}
 ]}')),
 ('{"url":"/eapi/user/playlist","uid":"111"}-4',json_object('cache','{"code":200,"playlist":[{"userId":222,"specialType":5,"subscribed":false,"id":104,"name":"别人主页","trackCount":3}]}')),
 ('{"url":"/other","uid":"111"}-5',json_object('cache','{"code":200,"playlist":[{"userId":111,"specialType":5,"subscribed":false,"id":105,"name":"其他接口","trackCount":4}]}')),
 ('{"url":"/eapi/user/playlist","uid":"111"}-6','bad');
INSERT INTO playlistTrackIds VALUES
 ('101','{"id":"101","trackIds":[{"id":"3"},{"id":"1"}]}'),
 ('103','{"id":"103","trackIds":[{"id":"2"}]}');
INSERT INTO dbTrack VALUES
 ('1','{"name":"曲一","artists":[{"name":"甲"}]}'),
 ('3','{"name":"曲三","artists":[{"name":"乙"},{"name":"丙"}]}');` + strings.Join(extraSQL, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if rc, _, _ := exec.Call(db, uintptr(unsafe.Pointer(sql)), 0, 0, 0); rc != 0 {
		t.Fatalf("populate fixture: sqlite error %d", rc)
	}
	return path
}

func TestPocketCloudLocalDiscoveryAndSelectedTracks(t *testing.T) {
	path := pocketTestCloudCache(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	accounts, err := pocketCloudLocalAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 2 || accounts[0].ID != "111" || accounts[0].Name != "测试" || accounts[1].ID != "333" || len(accounts[1].Lists) != 1 {
		t.Fatal("missing, foreign or stale account")
	}
	if accounts[0].Avatar != "https://p1.music.126.net/abcdefghijklmnopqrstuv==/123.jpg?param=96y96" || accounts[1].Avatar != "" {
		t.Fatal("missing account avatar or unexpected fallback")
	}
	lists := accounts[0].Lists
	if len(lists) != 2 || lists[0] != (pocketCloudPublicList{ID: "101", Name: "我的喜欢", Count: 2, Owned: true}) ||
		lists[1] != (pocketCloudPublicList{ID: "102", Name: "收藏的歌单", Count: 1, Cover: "https://p2.music.126.net/abcdefghijklmnopqrstuv==/456.jpg?param=96y96"}) {
		t.Fatal("wrong playlist ownership, count or order")
	}
	tracks, err := pocketCloudLocalTracks(ctx, lists[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 || tracks[0] != pocketProviderTrack(pocketNetease, "3", "曲三", "乙 / 丙") ||
		tracks[1] != pocketProviderTrack(pocketNetease, "1", "曲一", "甲") {
		t.Fatal("wrong song order or metadata")
	}
	for _, list := range []pocketCloudPublicList{lists[1], accounts[1].Lists[0], {ID: "101", Count: 3}} {
		if tracks, err := pocketCloudLocalTracks(ctx, list); !errors.Is(err, errPocketPartial) || len(tracks) != 0 {
			t.Fatal("accepted incomplete track data")
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("source changed")
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Fatal("unexpected sidecar")
	}
}

func TestPocketCloudLocalLargeLibrary(t *testing.T) {
	// The response and track arrays include unrelated fields, as in real
	// desktop caches. Their size must not truncate the projected metadata.
	pocketTestCloudCache(t, `
CREATE TEMP TABLE seq AS
    WITH RECURSIVE numbers(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM numbers WHERE n<1500)
    SELECT n FROM numbers;
INSERT INTO requestCache
    SELECT '{"url":"/eapi/user/playlist","uid":"' || (1000+n) || '"}-7',
           json_object('cache',json_object('code',200,'playlist',json_array(json_object(
               'userId',1000+n,'specialType',5,'subscribed',0,'id',2000+n,'name','喜欢','trackCount',0))))
    FROM seq WHERE n<=130;
INSERT INTO requestCache
    SELECT '{"url":"/eapi/user/playlist","uid":"999"}-8',
           json_object('cache',json_object('code',200,'playlist',json_group_array(json_object(
               'userId',999,'specialType',5,'subscribed',0,'id',3000+n,'name','歌单'||n,'trackCount',1500,
               'creator',json_object('nickname',printf('%.*c',300,'a')),
               'description',printf('%.*c',2100,'x')))))
    FROM seq;
INSERT INTO playlistTrackIds
    SELECT '3001',json_object('trackIds',json_group_array(json_object(
               'id',9000-n,'metadata',printf('%.*c',500,'y'))))
    FROM seq;
INSERT INTO dbTrack
    SELECT 9000-n,json_object('name','歌曲'||n,'artists',json_array(json_object(
               'name','歌手','metadata',printf('%.*c',CASE WHEN n=1 THEN 70000 ELSE 1 END,'z'))))
    FROM seq;`)
	ctx := context.Background()
	accounts, err := pocketCloudLocalAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 133 || accounts[0].ID != "999" || len(accounts[0].Name) != 300 || accounts[132].ID != "333" {
		t.Fatalf("missing accounts or truncated display name (%d accounts)", len(accounts))
	}
	lists := accounts[0].Lists
	if len(lists) != 1500 || lists[0].ID != "3001" || lists[1499].ID != "4500" {
		t.Fatalf("playlist count or order changed (%d lists)", len(lists))
	}
	tracks, err := pocketCloudLocalTracks(ctx, lists[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1500 {
		t.Fatalf("incomplete playlist (%d tracks)", len(tracks))
	}
	for i, track := range tracks {
		if track.ID != "netease:"+strconv.Itoa(8999-i) || track.Artist != "歌手" {
			t.Fatalf("missing metadata or incorrect order at track %d", i+1)
		}
	}
}

func TestPocketCloudLocalNewerIndex(t *testing.T) {
	pocketTestCloudCache(t, `
INSERT INTO requestCache VALUES
 ('{"url":"/eapi/user/playlist","uid":"555"}-7',json_object('cache','{"code":200,"playlist":[
    {"userId":555,"specialType":5,"subscribed":false,"id":104,"name":"喜欢","trackCount":1478},
    {"userId":555,"id":105,"name":"尚未同步","trackCount":3}
 ]}'));
CREATE TEMP TABLE seq AS
    WITH RECURSIVE numbers(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM numbers WHERE n<1486)
    SELECT n FROM numbers;
INSERT INTO playlistTrackIds
    SELECT '104',json_object('trackIds',json_group_array(json_object('id',3000-n))) FROM seq;
INSERT INTO playlistTrackIds VALUES ('105','{"trackIds":[{"id":"3"},{"id":"1"}]}');
INSERT INTO dbTrack
    SELECT 3000-n,json_object('name','曲目'||n,'artists',json_array(json_object('name','歌手'))) FROM seq;`)
	ctx := context.Background()
	accounts, err := pocketCloudLocalAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	lists := accounts[0].Lists
	if len(lists) != 2 || lists[0].Count != 1486 || lists[1].Count != 3 {
		t.Fatal("did not reconcile the two playlist counts")
	}
	tracks, err := pocketCloudLocalTracks(ctx, lists[0])
	if err != nil || len(tracks) != 1486 {
		t.Fatalf("newer index should import all songs: %v (%d rows)", err, len(tracks))
	}
	for i, track := range tracks {
		if track.ID != "netease:"+strconv.Itoa(2999-i) || track.Title == "" {
			t.Fatalf("missing or misplaced song at %d", i)
		}
	}
	if tracks, err := pocketCloudCachedSongs(ctx, lists[1]); !errors.Is(err, errPocketPartial) || len(tracks) != 0 {
		t.Fatal("accepted incomplete index")
	}
}

func TestPocketCloudLocalMissingMetadata(t *testing.T) {
	pocketTestCloudCache(t, `
INSERT INTO playlistTrackIds VALUES
 ('104','{"trackIds":[{"id":"3"},{"id":"2"},{"id":"4"},{"id":"5"},{"id":"1"}]}'),
 ('105','{"trackIds":[{"id":"3"},{"id":"3"}]}'),
 ('106','{"trackIds":[{"id":"3"},{"id":"x"}]}');
INSERT INTO dbTrack VALUES ('4','bad'),('5','{"name":"  "}');`)
	ctx := context.Background()
	list := pocketCloudPublicList{ID: "104", Count: 5}
	tracks, err := pocketCloudCachedSongs(ctx, list)
	if err != nil || len(tracks) != 5 {
		t.Fatalf("incomplete ID lookup: %v", err)
	}
	if tracks[0].Artist != "乙 / 丙" || tracks[4].Title != "曲一" {
		t.Fatal("lost valid details")
	}
	for i, id := range []string{"2", "4", "5"} {
		if tracks[i+1] != (pocketTrack{ID: "netease:" + id}) {
			t.Fatal("expected ordered ID-only song")
		}
	}
	if result, err := pocketCloudLocalTracks(ctx, list); !errors.Is(err, errPocketPartial) || len(result) != 0 {
		t.Fatal("offline lookup returned unfinished tracks")
	}
	for _, id := range []string{"105", "106"} {
		if result, err := pocketCloudCachedSongs(ctx, pocketCloudPublicList{ID: id, Count: 2}); !errors.Is(err, errPocketPartial) || len(result) != 0 {
			t.Fatal("accepted invalid or duplicate song ID")
		}
	}
}

func TestPocketCloudLocalOptionalTables(t *testing.T) {
	for _, query := range []string{"DROP TABLE playlistTrackIds", "ALTER TABLE playlistTrackIds RENAME COLUMN jsonStr TO other", "DELETE FROM playlistTrackIds", "UPDATE playlistTrackIds SET jsonStr='bad'"} {
		t.Run(query, func(t *testing.T) {
			pocketTestCloudCache(t, query)
			accounts, err := pocketCloudLocalAccounts(context.Background())
			if err != nil || len(accounts) != 2 || accounts[0].Lists[0].Count != 2 {
				t.Fatal("optional index required for account discovery")
			}
		})
	}
	t.Run("no details", func(t *testing.T) {
		pocketTestCloudCache(t, "DROP TABLE dbTrack")
		tracks, err := pocketCloudCachedSongs(context.Background(), pocketCloudPublicList{ID: "101", Count: 2})
		if err != nil || len(tracks) != 2 || tracks[0] != (pocketTrack{ID: "netease:3"}) || tracks[1] != (pocketTrack{ID: "netease:1"}) {
			t.Fatal("missing details should not hide the ID index")
		}
	})
}

func TestPocketCloudLocalCacheGuards(t *testing.T) {
	path := pocketTestCloudCache(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pocketCloudLocalAccounts(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation")
	}
	ctx = context.Background()
	if _, err := pocketCloudLocalTracks(ctx, pocketCloudPublicList{ID: "1x"}); !errors.Is(err, errPocketSource) {
		t.Fatal("invalid ID accepted")
	}
	if err := os.WriteFile(path+"-wal", []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}
	if accounts, err := pocketCloudLocalAccounts(ctx); !errors.Is(err, errPocketLocalCloud) || len(accounts) != 0 {
		t.Fatal("accepted stale cache with active WAL")
	}
	if err := os.Remove(path + "-wal"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := pocketCloudLocalAccounts(ctx); !errors.Is(err, errPocketLocalCloud) {
		t.Fatal("accepted invalid database")
	}
}
