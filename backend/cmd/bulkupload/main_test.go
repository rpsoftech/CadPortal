package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadPhotosGroupsByCode(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"Ganesh-1-1_2.jpg", "Ganesh-1-1.JPG", "ganesh-1-1_10.png", "Shiv-3-1.webp", "notes.txt", ".hidden.jpg"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)
	}
	got, err := readPhotos(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range got["ganesh-1-1"] {
		names = append(names, filepath.Base(p))
	}
	if strings.Join(names, ",") != "Ganesh-1-1.JPG,Ganesh-1-1_2.jpg,ganesh-1-1_10.png" || len(got["shiv-3-1"]) != 1 || len(got) != 2 {
		t.Errorf("photos = %v", got)
	}
}

func TestReadCSVMatchesHeadingsByName(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.csv")
	os.WriteFile(p, []byte("\ufeffSize,Code,Name,Category,ref_metal,Ref Weight G,Locked Alloy\nSize 1,Ganesh-1-1,Ganesh,Pendants,22KY,10.5,925\n,,,,,,\n"), 0o600)
	rows, err := readCSV(p)
	if err != nil || len(rows) != 1 || rows[0].Code != "Ganesh-1-1" || rows[0].size != "Size 1" || rows[0].RefWeightG != "10.5" || rows[0].RefMetal != "22KY" || rows[0].lock != "925" {
		t.Fatalf("%+v %v", rows, err)
	}
	os.WriteFile(p, []byte("code,name\n,No code\n"), 0o600)
	if _, err := readCSV(p); err == nil || !strings.Contains(err.Error(), "no code") {
		t.Errorf("a row without a code: %v", err)
	}
}
