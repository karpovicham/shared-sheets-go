package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"shared-sheets-go/internal/config"
)

func TestInitConfig(t *testing.T) {
	t.Setenv(config.FolderEnv, "demo")
	path := filepath.Join(t.TempDir(), "config.yaml")
	var out bytes.Buffer
	if err := initConfig(t.Context(), path, strings.NewReader("https://drive.google.com/drive/u/0/folders/demo/?usp=sharing\n"), &out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "folder_id: demo") {
		t.Fatal("folder missing")
	}
	if err := initConfig(t.Context(), path, strings.NewReader("another\n"), io.Discard); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(data, after) {
		t.Fatal("config replaced")
	}
}

func TestRejectFolderInput(t *testing.T) {
	for _, v := range []string{"root", "", "https://example.test/drive/folders/demo", "https://docs.google.com/spreadsheets/d/demo", "GOCSPX-test", "AIzaTest", "a b"} {
		if _, err := folderID(v); err == nil {
			t.Fatalf("accepted %q", v)
		}
	}
}
