package securestore

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	everyone    = "WD"
	errDiskFull = windows.ERROR_DISK_FULL
)

func shareWithEveryone(t *testing.T, folder string) {
	t.Helper()
	if err := setAccess(folder, "FA", everyone); err != nil {
		t.Fatal(err)
	}
}

func setRights(t *testing.T, path string, allowed rights) {
	t.Helper()
	obeyAccessLists(t)
	if err := setAccess(path, map[rights]string{allRights: "FA", readingOnly: "FRFX", noRights: "RC"}[allowed], everyone); err != nil {
		t.Fatal(err)
	}
}

// Git Bash, which runs the tests in CI, gives administrators' programs a privilege that lets them delete
// files whatever the access list says. The app does not have it when it is started normally.
func obeyAccessLists(t *testing.T) {
	t.Helper()
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES, &token); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = token.Close() }()
	disabled := windows.Tokenprivileges{PrivilegeCount: 1}
	if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr("SeRestorePrivilege"), &disabled.Privileges[0].Luid); err != nil {
		t.Fatal(err)
	}
	if err := windows.AdjustTokenPrivileges(token, false, &disabled, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func checkOnlyForUser(t *testing.T, path string) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Error(err)
		return
	}
	list, _, err := descriptor.DACL()
	if err != nil {
		t.Fatal(err)
	}
	var entry *windows.ACCESS_ALLOWED_ACE
	if list != nil && list.AceCount == 1 {
		if err := windows.GetAce(list, 0, &entry); err != nil {
			t.Fatal(err)
		}
	}
	if entry == nil || !user.User.Sid.Equals((*windows.SID)(unsafe.Pointer(&entry.SidStart))) {
		t.Errorf("%s has the access list %s", path, descriptor)
	}
}

// makeUnreadable locks a byte of a file until the returned function is called. Reading that byte fails, as it would on a
// broken disk.
func makeUnreadable(t *testing.T, path string, position int) (undo func()) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	region := windows.Overlapped{Offset: uint32(position)}
	if err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &region); err != nil {
		t.Fatal(err)
	}
	return func() { _ = file.Close() }
}

func TestUnreadableBlockOfTheDatabase(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	for i := range 20 {
		save(t, store, ID{7, byte(i)}, strings.Repeat("long ", 200))
	}
	want := everything(t, store)
	closeStore(t, store)
	database := readFile(t, paths.Database)
	inBlock := make(map[ID]bool)
	position := bytes.LastIndex(database, storedRow(ID{7, 5}, recordRows(t, paths)[ID{7, 5}])) + 500
	for id, data := range recordRows(t, paths) {
		row := storedRow(id, data)
		start := bytes.LastIndex(database, row)
		inBlock[id] = start/blockSize <= position/blockSize && position/blockSize <= (start+len(row)-1)/blockSize
	}

	undo := makeUnreadable(t, paths.Database, position)
	defer undo()
	store = openJournal(t, paths, sampleKey)
	checkReadable(t, store, want)
	found := everything(t, store)
	for id := range inBlock {
		if _, readable := found[id]; readable == inBlock[id] {
			t.Errorf("%v can be read: %v", id, readable)
		}
	}
	if damage := damageOf(store); len(damage) < 2 || damage[0] != `database unreadable` {
		t.Errorf("damage %q", damage)
	}

	undo()
	if err := store.Repair(t.Context(), func(*Tx) error { return nil }); !errors.Is(err, ErrChangedElsewhere) {
		t.Errorf("a repair after the disk works again: %v", err)
	}
	closeStore(t, store)
	store = openJournal(t, paths, sampleKey)
	if got := everything(t, store); store.Damage() != nil || !maps.Equal(got, want) {
		t.Errorf("damage %q after the disk works again", damageOf(store))
	}
}

func TestUnreadableKeySlot(t *testing.T) {
	paths := newJournal(t)
	defer makeUnreadable(t, paths.Database, pageSize+100)()
	store := openJournal(t, paths, sampleKey)
	if got := damageOf(store); !slices.Equal(got, []string{`database unreadable`, `key slot changed`}) {
		t.Errorf("damage %q", got)
	}
}

func TestUnreadableFileIsDamage(t *testing.T) {
	paths := journalWithFiles(t)
	photoPath := pathOf(t, paths, photo)
	store := openJournal(t, paths, sampleKey)
	defer makeUnreadable(t, photoPath, pieceSize+pieceOverhead)()
	if got := fullCheck(t, store); !slices.Equal(got, []string{`file unreadable 0701 "a photo"`}) {
		t.Errorf("got %q", got)
	}
}
