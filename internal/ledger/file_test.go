package ledger

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// member is a device that joined the family of code.
func member(t *testing.T, code string) *Node {
	t.Helper()
	n := newNode(t, nil)
	n.SetKey(must(n.Store.SetFamily(code)))
	return n
}

func TestFamilyFileRoundTrip(t *testing.T) {
	src := member(t, testCode)
	s := src.Store
	kept := mustSave(t, s, expense("Продукты", 150000))
	gone := mustSave(t, s, expense("Дети", 1000))
	if err := s.Delete(gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRates("2026-12-01", map[string]float64{"RUB": 80}); err != nil {
		t.Fatal(err)
	}
	unknown := Cell{Entity: kept.ID, Field: "receipt", Value: "photo-1", TS: time.Now().UnixMilli(), Device: "newer-app"}
	if _, err := s.Merge([]Cell{unknown}); err != nil {
		t.Fatal(err)
	}
	data, err := src.File()
	if err != nil {
		t.Fatal(err)
	}
	if !IsFamilyFile(data) || !bytes.HasPrefix(data, []byte(fileHead)) {
		t.Fatalf("File() = %d bytes without the family file head", len(data))
	}

	dst := member(t, testCode)
	changed, merged := 0, 0
	dst.OnChange = func() { changed++ }
	dst.OnMerge = func() { merged++ }
	lan := newLAN(dst)
	store, n, err := lan.LoadFile(data)
	if err != nil || store != dst.Store || n == 0 {
		t.Fatalf("LoadFile = %v, %d, %v; want its store and changes", store, n, err)
	}
	if changed != 1 || merged != 0 {
		t.Errorf("loading a file fired OnChange %d times and OnMerge %d; want 1 and 0", changed, merged)
	}
	want, err := src.Store.All()
	if err != nil {
		t.Fatal(err)
	}
	got, err := dst.Store.All()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("loaded cells differ:\ngot  %+v\nwant %+v", got, want)
	}

	_, n, err = lan.LoadFile(data)
	if err != nil || n != 0 {
		t.Fatalf("reloading the same file = %d, %v; want 0, nil", n, err)
	}
	if changed != 1 || merged != 0 {
		t.Errorf("reloading fired OnChange %d times and OnMerge %d; want 1 and 0", changed, merged)
	}
}

func TestFamilyFileOtherVersion(t *testing.T) {
	src := member(t, testCode)
	mustSave(t, src.Store, expense("Продукты", 100))
	data, err := src.File()
	if err != nil {
		t.Fatal(err)
	}
	newer := append([]byte("greedster-file/2\n"), data[len(fileHead):]...)
	if !IsFamilyFile(newer) {
		t.Fatal("IsFamilyFile rejected another version")
	}
	if _, _, err := newLAN(member(t, testCode)).LoadFile(newer); !errors.Is(err, ErrOtherVersion) {
		t.Fatalf("newer file version: %v, want ErrOtherVersion", err)
	}
}

func TestFamilyFileDamagedOrCut(t *testing.T) {
	src := member(t, testCode)
	mustSave(t, src.Store, expense("Продукты", 150000))
	data, err := src.File()
	if err != nil {
		t.Fatal(err)
	}
	flipped := slices.Clone(data)
	flipped[len(flipped)-1] ^= 0xff // the header still proves the key; the body fails authentication
	for name, in := range map[string][]byte{
		"not a family file":     []byte("greedster/4\nand then some"),
		"cut inside the header": data[:len(fileHead)+headerSize-1],
		"body cut short":        data[:len(data)-10],
		"one flipped byte":      flipped,
	} {
		t.Run(name, func(t *testing.T) {
			dst := member(t, testCode)
			before, err := dst.Store.All()
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := newLAN(dst).LoadFile(in); !errors.Is(err, ErrDamaged) {
				t.Fatalf("LoadFile = %v, want ErrDamaged", err)
			}
			after, err := dst.Store.All()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(before, after) {
				t.Fatalf("a damaged file changed the store: %+v", after)
			}
		})
	}
}

func TestFamilyFileReachesOnlyItsFamily(t *testing.T) {
	src := member(t, otherCode)
	mustSave(t, src.Store, expense("Продукты", 100))
	data, err := src.File()
	if err != nil {
		t.Fatal(err)
	}
	ours, theirs := member(t, testCode), member(t, otherCode)
	store, changed, err := newLAN(ours, theirs).LoadFile(data)
	if err != nil || store != theirs.Store || changed == 0 {
		t.Fatalf("LoadFile = %v, %d, %v; want only the matching family changed", store, changed, err)
	}
	if got, err := ours.Store.All(); err != nil || len(got) != 0 {
		t.Fatalf("the other family got cells: %+v, %v", got, err)
	}
	if got, err := theirs.Store.All(); err != nil || len(got) == 0 {
		t.Fatalf("the matching family stayed empty: %+v, %v", got, err)
	}
}

// TestFamilyFileAhead: a clock once set far ahead leaves a family's timestamps far past the clock, with none between
// where the later writes took their place. One load brings everything all the same, on a device with a right clock.
func TestFamilyFileAhead(t *testing.T) {
	src, dst := member(t, testCode), member(t, testCode)
	now := time.Now()
	for i := range 4 {
		c := Cell{Entity: strings.Repeat("A", 26), Field: "note", Value: fmt.Sprint(i), TS: now.AddDate(0, 0, 29*(i+1)).UnixMilli(), Device: "peer"}
		if n, err := src.Store.Merge([]Cell{c}); n != 1 || err != nil {
			t.Fatalf("preparing %+v: %d, %v", c, n, err)
		}
	}
	mustSave(t, src.Store, expense("Продукты", 150000))
	if _, n, err := newLAN(dst).LoadFile(must(src.File())); n != 1 || err != nil {
		t.Errorf("the file brought %d entries, %v; want 1", n, err)
	}
	if got, want := must(dst.Store.All()), must(src.Store.All()); !slices.Equal(got, want) {
		t.Errorf("one load left cells out:\ngot  %+v\nwant %+v", got, want)
	}
}

// TestFamilyFileIsNoSyncStep: a file lies in chats and mail. Whoever holds it and posts it to devices on a LAN must get
// no cells and not learn which device is the family's, and a sync step caught on the LAN must not load as a file.
func TestFamilyFileIsNoSyncStep(t *testing.T) {
	n := member(t, testCode)
	mustSave(t, n.Store, expense("Продукты", 150000))
	box := must(n.File())[len(fileHead):]
	var answers []string
	for _, d := range []*Node{n, member(t, otherCode)} {
		w := httptest.NewRecorder()
		newLAN(d).ServeHTTP(w, httptest.NewRequest(http.MethodPost, syncPath, bytes.NewReader(box)))
		if w.Code != http.StatusForbidden {
			t.Errorf("a file posted as a sync got %d, want 403", w.Code)
		}
		answers = append(answers, fmt.Sprint(w.Code, w.Header(), w.Body))
	}
	if answers[0] != answers[1] {
		t.Errorf("the family's device answers %q, a neighbour's %q: a file tells them apart", answers[0], answers[1])
	}

	step := must(n.seal(syncMsg{Sent: []string{""}, Cells: must(n.Store.All())}))
	if _, _, err := newLAN(member(t, testCode)).LoadFile(append([]byte(fileHead), step...)); !errors.Is(err, ErrOtherFamily) {
		t.Errorf("a sync step loaded as a file: %v, want ErrOtherFamily", err)
	}
}

// TestFamilyFileWithoutCode: a ledger that has not joined a family, or lost its code, has no key, so it neither saves a file
// nor stands in the way of loading one into another family. A file of none of the others may be of the one with the lost code.
func TestFamilyFileWithoutCode(t *testing.T) {
	blank, papa := newNode(t, nil), member(t, testCode)
	if data, err := blank.File(); err == nil {
		t.Errorf("a ledger without a code saved a file of %d bytes", len(data))
	}
	mustSave(t, papa.Store, expense("Продукты", 150000))
	mama := member(t, testCode)
	if store, _, err := newLAN(blank, mama).LoadFile(must(papa.File())); err != nil || store != mama.Store {
		t.Errorf("a ledger without a code stopped the load: %v", err)
	}
	if err := blank.Store.Set("family", foreign(otherCode)); err != nil {
		t.Fatal(err)
	}
	if store, _, err := newLAN(blank, mama).LoadFile(must(papa.File())); err != nil || store != mama.Store {
		t.Errorf("a ledger with a lost code stopped the load: %v", err)
	}
	if _, _, err := newLAN(blank, member(t, NewFamilyCode())).LoadFile(must(papa.File())); !errors.Is(err, ErrCodeLost) {
		t.Errorf("a file that no code here opens, one of them lost: %v, want ErrCodeLost", err)
	}
}

// TestFamilyFileMarksDeviceSeen: a device that sends files instead of syncing is not missing for the others, but the
// only device of a family leaves no mark: loaded after it is lost, the mark would pass for a device that keeps the entries.
func TestFamilyFileMarksDeviceSeen(t *testing.T) {
	papa, mama := member(t, testCode), member(t, testCode)
	mustSave(t, papa.Store, expense("Продукты", 150000))
	if _, _, err := newLAN(mama).LoadFile(must(papa.File())); err != nil {
		t.Fatal(err)
	}
	if ds := must(mama.Store.Devices()); len(ds) != 0 {
		t.Fatalf("the file of a family's only device lists %+v", ds)
	}

	for _, n := range []*Node{papa, mama} { // they met on the LAN once, long ago
		if err := n.Store.markSeen("2026-10-01"); err != nil {
			t.Fatal(err)
		}
	}
	for _, way := range [][2]*Node{{papa, mama}, {mama, papa}} {
		if _, err := way[1].Store.Merge(must(way[0].Store.All())); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := newLAN(mama).LoadFile(must(papa.File())); err != nil {
		t.Fatal(err)
	}
	if ds := must(mama.Store.Devices()); len(ds) != 1 || ds[0].Seen != time.Now().Format(time.DateOnly) {
		t.Fatalf("after Papa's file Mama knows %+v, want him seen today", ds)
	}
}

func TestFamilyFileTooBig(t *testing.T) {
	src := member(t, testCode)
	big := strings.Repeat("a", maxBody+1)
	cell := Cell{Entity: "AAAAAAAAAAAAAAAAAAAAAAAAAA", Field: "note", Value: big, TS: time.Now().UnixMilli(), Device: "peer"}
	if changed, err := src.Store.Merge([]Cell{cell}); changed != 1 || err != nil {
		t.Fatalf("saving the huge cell: %d, %v", changed, err)
	}
	if data, err := src.File(); !errors.Is(err, ErrTooBig) || data != nil {
		t.Fatalf("File = %d bytes, %v; want ErrTooBig", len(data), err)
	}
}
