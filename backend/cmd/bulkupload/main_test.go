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
	got, _, err := readPhotos(dir)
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

// Keyur (Dec 26): a photo column lets codes and categories change without renaming photo files.
func TestPhotoColumnSeparateFromCode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.csv")
	os.WriteFile(p, []byte("code,name,photo\nVayu-Lakshmi-1-1,Lakshmi,IMG_2041.JPG\nGanesh-1-1,Ganesh,\n"), 0o600)
	rows, err := readCSV(p)
	if err != nil || rows[0].photo != "IMG_2041" || rows[1].photo != "" {
		t.Fatalf("%+v %v", rows, err)
	}
	// As readPhotos groups them: IMG_2041 looks like photo 2041 of "img".
	byName := map[string][]string{
		"img":        {"IMG_2041.jpg", "IMG_2041_2.jpg"},
		"ganesh-1-1": {"Ganesh-1-1.jpg"},
		"spare-9-9":  {"Spare-9-9.jpg"},
	}
	all := []string{"IMG_2041_2.jpg", "IMG_2041.jpg", "Ganesh-1-1.jpg", "Spare-9-9.jpg"}
	byCode, missing := photosByCode(rows, byName, all)
	if got := byCode["vayu-lakshmi-1-1"]; len(got) != 2 || got[0] != "IMG_2041.jpg" {
		t.Errorf("named photos, first one first: %v", got)
	}
	if len(byCode["vayu-lakshmi-1-1"]) != 2 || len(byCode["ganesh-1-1"]) != 1 || len(missing) != 0 {
		t.Errorf("by code: %v missing %v", byCode, missing)
	}
	if _, ok := byCode["img"]; ok {
		t.Error("a photo a row names should not also count as a design code")
	}
	if len(byCode["spare-9-9"]) != 1 {
		t.Error("a photo no row names keeps its own name as the code, as before")
	}
	rows = append(rows, row{Line: 4, Code: "X-1", photo: "nope"})
	if _, missing := photosByCode(rows, byName, all); len(missing) != 1 || missing[0].Code != "X-1" {
		t.Errorf("a row naming a photo that is not there: %v", missing)
	}
}

func TestPhotoBase(t *testing.T) {
	for in, want := range map[string]string{
		"IMG_2041.JPG":          "IMG_2041",
		"IMG_2041":              "IMG_2041",
		`photos\Lakshmi 1.jpeg`: "Lakshmi 1",
		"Ganesh-1-1_2.jpg":      "Ganesh-1-1_2",
		"":                      "",
	} {
		if got := photoBase(in); got != want {
			t.Errorf("photoBase(%q) = %q, want %q", in, got, want)
		}
	}
}
