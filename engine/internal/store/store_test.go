package store

import (
	"testing"
	"time"

	"benchplatform/internal/model"
)

func TestSaveGetListRoundTrip(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	older := &model.Run{ID: "a", Status: "completed", CreatedAt: time.Now().Add(-time.Hour)}
	newer := &model.Run{ID: "b", Status: "running", CreatedAt: time.Now(), Integrations: []*model.IntegrationResult{{ID: "x"}}}
	for _, r := range []*model.Run{older, newer} {
		if err := s.Save(r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Get("b")
	if err != nil || got.Status != "running" || len(got.Integrations) != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	list, _ := s.List()
	if len(list) != 2 || list[0].ID != "b" {
		t.Fatalf("history should be newest first: %+v", list)
	}
	if _, err := s.Get("missing"); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := s.MarkInterrupted(); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get("b"); got.Status != "interrupted" {
		t.Fatalf("status = %s", got.Status)
	}
}

func TestRawRoundTripAndPathSafety(t *testing.T) {
	s, _ := New(t.TempDir())
	lat := make([]uint32, 10000)
	for i := range lat {
		lat[i] = uint32(i * 3)
	}
	rel, err := s.WriteRaw("r1", "go/framework/json_c64_r1", lat)
	if err != nil {
		t.Fatal(err)
	}
	back, err := s.ReadRaw("r1", rel)
	if err != nil || len(back) != len(lat) || back[9999] != lat[9999] || back[1] != 3 {
		t.Fatalf("round trip failed: %v len=%d", err, len(back))
	}
	files, _ := s.RawFiles("r1")
	if len(files) != 1 || files[0] != rel {
		t.Fatalf("files = %v", files)
	}
	if _, err := s.ReadRaw("r1", "../../run.json"); err == nil {
		t.Fatal("path traversal must be rejected")
	}
	if _, err := s.WriteRaw("../x", "a", nil); err == nil {
		t.Fatal("bad run id must be rejected")
	}
}

func TestWriteTextRoundTrip(t *testing.T) {
	s, _ := New(t.TempDir())
	rel, err := s.WriteText("r1", "framework/go-gin/json_c64_r1000_1", []byte("hello Zrk"))
	if err != nil || rel != "framework/go-gin/json_c64_r1000_1.txt.gz" {
		t.Fatalf("%v %q", err, rel)
	}
	f, err := s.OpenRaw("r1", rel)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if st, _ := f.Stat(); st.Size() == 0 {
		t.Fatal("empty file")
	}
	if _, err := s.WriteText("r1", "../../x", nil); err == nil {
		t.Fatal("path traversal must be rejected")
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadSnapshot(); got != nil || err != nil {
		t.Fatalf("no snapshot yet must be (nil, nil), got %v %v", got, err)
	}
	snap := &model.Run{ID: "snap", Status: "completed", Integrations: []*model.IntegrationResult{{ID: "go-gin", Fingerprint: "f"}}}
	if err := s.SaveSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadSnapshot()
	if err != nil || got == nil || got.ID != "snap" || got.Integrations[0].Fingerprint != "f" {
		t.Fatalf("%v %+v", err, got)
	}
}
