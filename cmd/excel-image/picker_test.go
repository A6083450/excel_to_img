package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWorkbookPickerShowsFoldersAndSupportedFiles(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{"报价.XLSX", "台账.xlsm", "旧表.xls", "照片.png", "~$报价.xlsx", ".hidden.xlsx"} {
		if err := os.WriteFile(filepath.Join(directory, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(directory, "归档"), 0700); err != nil {
		t.Fatal(err)
	}
	entries, err := listWorkbooks(directory)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"归档", "台账.xlsm", "报价.XLSX"}) {
		t.Fatalf("picker entries = %v", names)
	}
}
