package update

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type fakeRelease struct {
	srv   *httptest.Server
	r     *Result
	files map[string][]byte
	fails map[string]*atomic.Int32
}

func newRelease(t *testing.T, sums map[string]string) *fakeRelease {
	arch := fallbackArch()
	f := &fakeRelease{files: map[string][]byte{
		PkgName + "_9.9.9_" + arch + ".ipk": []byte("main package"),
		"other-pkg_2.1.0_" + arch + ".ipk":  []byte("other package"),
	}, fails: map[string]*atomic.Int32{}}
	var lines []string
	for n, b := range f.files {
		h := sha256.Sum256(b)
		s := hex.EncodeToString(h[:])
		if v, ok := sums[n]; ok {
			s = v
		}
		lines = append(lines, s+"  "+n)
		f.fails[n] = &atomic.Int32{}
	}
	f.files["sha256sums.txt"] = []byte(strings.Join(lines, "\n") + "\n")
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := strings.TrimPrefix(r.URL.Path, "/")
		if c := f.fails[n]; c != nil && c.Load() > 0 {
			c.Add(-1)
			w.Header().Set("Content-Length", "1000")
			w.Write([]byte("cut"))
			return
		}
		b, ok := f.files[n]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(f.srv.Close)
	f.r = &Result{Latest: "9.9.9", Available: true}
	for n, b := range f.files {
		f.r.Assets = append(f.r.Assets, Asset{Name: n, URL: f.srv.URL + "/" + n, Size: int64(len(b))})
	}
	return f
}

func setup(t *testing.T) *[][]string {
	t.Helper()
	tmpDir = t.TempDir()
	retryPause = 0
	OldZashPath = filepath.Join(t.TempDir(), "index.html")
	OldXrayPath = filepath.Join(t.TempDir(), "xray")
	var calls [][]string
	old := runPkg
	runPkg = func(w io.Writer, name string, args ...string) error {
		for _, a := range args[1:] {
			if strings.HasPrefix(a, "/") {
				if _, err := os.Stat(a); err != nil {
					return fmt.Errorf("file missing at install time: %s", a)
				}
			}
		}
		calls = append(calls, append([]string{name}, args...))
		return nil
	}
	t.Cleanup(func() { runPkg = old })
	return &calls
}

func TestInstallDownloadsAllThenInstallsOnce(t *testing.T) {
	calls := setup(t)
	f := newRelease(t, nil)
	var out strings.Builder
	if err := Install(f.srv.Client(), f.r, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if len(*calls) != 1 {
		t.Fatalf("want one package command, got %v", *calls)
	}
	c := strings.Join((*calls)[0], " ")
	if !strings.Contains(c, PkgName+"_") || strings.Contains(c, "other-pkg") {
		t.Fatalf("only the main package must be installed: %s", c)
	}
	if strings.Index(out.String(), "all packages downloaded") < strings.LastIndex(out.String(), "SHA256 OK") {
		t.Fatalf("installed before all downloads:\n%s", out.String())
	}
	if ents, _ := os.ReadDir(tmpDir); len(ents) != 0 {
		t.Fatalf("downloads left in tmp: %v", ents)
	}
}

func TestBadSumInstallsNothing(t *testing.T) {
	calls := setup(t)
	arch := fallbackArch()
	f := newRelease(t, map[string]string{PkgName + "_9.9.9_" + arch + ".ipk": strings.Repeat("0", 64)})
	err := Install(f.srv.Client(), f.r, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("got %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("nothing may be installed when the download is bad: %v", *calls)
	}
}

func TestDownloadRetries(t *testing.T) {
	calls := setup(t)
	f := newRelease(t, nil)
	f.fails[PkgName+"_9.9.9_"+fallbackArch()+".ipk"].Store(2)
	var out strings.Builder
	if err := Install(f.srv.Client(), f.r, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "retrying (3/3)") || len(*calls) != 1 {
		t.Fatalf("expected two retries then install:\n%s", out.String())
	}
}

func TestUpdateRemovesOldZash(t *testing.T) {
	calls := setup(t)
	os.WriteFile(OldZashPath, []byte("old"), 0644)
	f := newRelease(t, nil)
	if err := Install(f.srv.Client(), f.r, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 || !strings.Contains(strings.Join((*calls)[1], " "), OldZashPkg) {
		t.Fatalf("old zashboard add-on must be removed after the update: %v", *calls)
	}
}

func TestUpdateRemovesOldXray(t *testing.T) {
	calls := setup(t)
	os.WriteFile(OldXrayPath, []byte("old"), 0755)
	f := newRelease(t, nil)
	if err := Install(f.srv.Client(), f.r, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 || !strings.Contains(strings.Join((*calls)[1], " "), OldXrayPkg) {
		t.Fatalf("old xray add-on must be removed after the update: %v", *calls)
	}
}
