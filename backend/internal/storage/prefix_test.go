package storage

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestCleanPrefix(t *testing.T) {
	for in, want := range map[string]string{"": "", " test ": "test/", "test/": "test/", "cad-test_2/": "cad-test_2/"} {
		if got, err := CleanPrefix(in); err != nil || got != want {
			t.Errorf("CleanPrefix(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"/test/", "a/b/", "../", "te st/", "-x/"} {
		if _, err := CleanPrefix(bad); err == nil {
			t.Errorf("CleanPrefix(%q) should be refused", bad)
		}
	}
}

func TestPrefixedStore(t *testing.T) {
	mem := NewMemory()
	if WithPrefix(mem, "") != Store(mem) {
		t.Fatal("no prefix leaves the store as it is")
	}
	s := WithPrefix(mem, "test/")
	ctx := context.Background()
	if err := s.Put(ctx, "cad/A/1.3dm.gz", bytes.NewReader([]byte("cad"))); err != nil {
		t.Fatal(err)
	}
	if err := s.PutMedia(ctx, "media/A/2.jpg", "image/jpeg", strings.NewReader("jpg")); err != nil {
		t.Fatal(err)
	}
	if _, ok := mem.Objects["test/cad/A/1.3dm.gz"]; !ok {
		t.Fatalf("objects = %v", mem.Keys())
	}
	if _, ok := mem.Objects["test/media/A/2.jpg"]; !ok {
		t.Fatalf("objects = %v", mem.Keys())
	}
	rc, err := s.Get(ctx, "media/A/2.jpg")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if string(b) != "jpg" {
		t.Errorf("read %q", b)
	}
	if u, err := s.PresignView(ctx, "media/A/2.jpg", "image/jpeg", time.Minute); err != nil || !strings.Contains(u, "test/media/A/2.jpg") {
		t.Errorf("view link %q %v", u, err)
	}
	if err := s.Delete(ctx, "cad/A/1.3dm.gz"); err != nil {
		t.Fatal(err)
	}
	if _, ok := mem.Objects["test/cad/A/1.3dm.gz"]; ok {
		t.Error("delete must remove the prefixed object")
	}
}
