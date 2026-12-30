package repository

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"testing"

	"github.com/SeltikHD/AniLoom/internal/provider"
)

func TestRemoteApprovalAndAtomicUpdate(t *testing.T) {
	c := Catalog{Store: provider.Store{Dir: t.TempDir()}}
	var index Index
	indexBytes, err := os.ReadFile("../../../examples/providers/repository/index.json")
	if err != nil || json.Unmarshal(indexBytes, &index) != nil {
		t.Fatal("invalid index fixture", err)
	}
	snapshot := Snapshot{URL: "https://example.test/index.json", Index: index}
	if err := snapshot.validate(); err != nil {
		t.Fatal(err)
	}
	r := index.Providers[0]
	data, err := os.ReadFile("../../../examples/providers/repository/synthetic.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.installBytes(r, index.ID, data, false); err != nil {
		t.Fatal(err)
	}
	row, err := c.Store.Info(r.ID)
	if err != nil || row.Approved || row.Repository != index.ID {
		t.Fatalf("installation: %+v %v", row, err)
	}
	if runtime.GOOS != "linux" {
		if c.Store.Approve(r.ID) == nil {
			t.Fatal("remote package approved without Linux sandbox support")
		}
		return
	}
	if err = c.Store.Approve(r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = c.installBytes(r, index.ID, append(data, 0), true); err == nil {
		t.Fatal("invalid checksum accepted")
	}
	row, err = c.Store.Info(r.ID)
	if err != nil || !row.Approved {
		t.Fatalf("failed update removed approval: %+v %v", row, err)
	}
	r.Version = "0.2.0"
	row.Manifest.Version = r.Version
	manifest, _ := json.Marshal(row.Manifest)
	updated := makeZIP(t, map[string][]byte{"manifest.json": manifest, "provider.js": []byte("function search(){return []}")})
	r.SHA256 = fmt.Sprintf("%x", sha256.Sum256(updated))
	if _, err = c.installBytes(r, index.ID, updated, true); err != nil {
		t.Fatal(err)
	}
	row, err = c.Store.Info(r.ID)
	if err != nil || row.Approved || row.Version != r.Version {
		t.Fatalf("update: %+v %v", row, err)
	}
}

func TestArchiveTraversalAndCrossOriginRejected(t *testing.T) {
	c := Catalog{Store: provider.Store{Dir: t.TempDir()}}
	data := makeZIP(t, map[string][]byte{"../manifest.json": {1}})
	_, err := c.installBytes(Record{SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}, "example", data, false)
	if err == nil {
		t.Fatal("archive traversal accepted")
	}
	base, _ := httpsURL("https://example.test/index.json")
	if _, err := packageURL(base, "https://other.example.test/pkg.zip"); err == nil {
		t.Fatal("cross-origin ZIP accepted")
	}
}

func makeZIP(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
