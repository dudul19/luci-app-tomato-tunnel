package update

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	PkgName    = "luci-app-tomato-tunnel"
	OldXrayPkg = "tomato-tunnel-xray"
	OldZashPkg = "tomato-tunnel-zashboard"
)

var (
	OldXrayPath = "/usr/libexec/tomato-tunnel/xray"
	OldZashPath = "/usr/share/tomato-tunnel/zashboard/index.html"
)

func OldXrayInstalled() bool {
	st, err := os.Stat(OldXrayPath)
	return err == nil && st.Mode().IsRegular()
}

func freeBytes(path string) (int64, bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(path, &fs) != nil {
		return 0, false
	}
	return int64(fs.Bavail) * int64(fs.Bsize), true
}

func pkgRemove(name string, w io.Writer) error {
	mgr, _ := PkgManager()
	var err error
	if mgr == "apk" {
		err = runPkg(w, "apk", "del", name)
	} else {
		err = runPkg(w, "opkg", "remove", name)
	}
	if err != nil {
		return fmt.Errorf("%s failed: %v", mgr, err)
	}
	return nil
}

func OldZashInstalled() bool {
	st, err := os.Stat(OldZashPath)
	return err == nil && st.Mode().IsRegular()
}

func RemoveOldZash(w io.Writer) error {
	if !OldZashInstalled() {
		return nil
	}
	if err := pkgRemove(OldZashPkg, w); err != nil {
		return err
	}
	fmt.Fprintln(w, "removed the old Zashboard add-on (Zashboard is built in since 1.9.0)")
	return nil
}

func RemoveOldXray(w io.Writer) error {
	if !OldXrayInstalled() {
		return nil
	}
	if err := pkgRemove(OldXrayPkg, w); err != nil {
		return err
	}
	fmt.Fprintln(w, "removed the old Xray add-on (Xray is built in since 1.9.0)")
	return nil
}

var File = func() string {
	if d := os.Getenv("TT_RUNDIR"); d != "" {
		return d + "/update.json"
	}
	return "/var/run/tomato-tunnel/update.json"
}()

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type Result struct {
	Available bool    `json:"available"`
	Current   string  `json:"current"`
	Latest    string  `json:"latest"`
	Pre       bool    `json:"prerelease"`
	Notes     string  `json:"notes"`
	Page      string  `json:"page"`
	Published string  `json:"published"`
	Checked   int64   `json:"checked"`
	Assets    []Asset `json:"assets,omitempty"`
	Error     string  `json:"error,omitempty"`
}

type release struct {
	Tag        string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Body       string  `json:"body"`
	HTMLURL    string  `json:"html_url"`
	Published  string  `json:"published_at"`
	Assets     []Asset `json:"assets"`
}

func Check(cl *http.Client, repo, channel, current string) (*Result, error) {
	repo = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(repo), "https://"), "github.com/"), "/")
	if strings.Count(repo, "/") != 1 {
		return nil, fmt.Errorf("repository must look like owner/name")
	}
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/"+repo+"/releases?per_page=10", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "tomato-tunnel/"+current)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return nil, fmt.Errorf("repository %s not found or has no releases", repo)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub API: HTTP %d", resp.StatusCode)
	}
	var rels []release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rels); err != nil {
		return nil, err
	}
	for _, r := range rels {
		if r.Draft || (r.Prerelease && channel != "beta") {
			continue
		}
		latest := strings.TrimPrefix(r.Tag, "v")
		return &Result{
			Available: Newer(latest, current), Current: current, Latest: latest, Pre: r.Prerelease,
			Notes: r.Body, Page: r.HTMLURL, Published: r.Published, Checked: time.Now().Unix(), Assets: r.Assets,
		}, nil
	}
	return &Result{Current: current, Latest: current, Checked: time.Now().Unix()}, nil
}

func Save(r *Result) {
	b, _ := json.Marshal(r)
	os.WriteFile(File+".tmp", b, 0644)
	os.Rename(File+".tmp", File)
}

func Newer(a, b string) bool {
	pa, sa := parse(a)
	pb, sb := parse(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	if sa == sb {
		return false
	}
	if sa == "" {
		return true
	}
	if sb == "" {
		return false
	}
	return sa > sb
}

func parse(v string) ([3]int, string) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	suf := ""
	if i := strings.IndexAny(v, "-+~"); i >= 0 {
		v, suf = v[:i], v[i+1:]
	}
	for i, p := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out, suf
}

func PkgManager() (string, []string) {
	if _, err := os.Stat("/etc/apk/arch"); err == nil {
		b, _ := os.ReadFile("/etc/apk/arch")
		var archs []string
		for _, a := range strings.Fields(string(b)) {
			archs = append(archs, a)
		}
		return "apk", append(archs, fallbackArch())
	}
	out, _ := exec.Command("opkg", "print-architecture").Output()
	type pa struct {
		name string
		prio int
	}
	var list []pa
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 3 && f[0] == "arch" && f[1] != "all" && f[1] != "noarch" {
			p, _ := strconv.Atoi(f[2])
			list = append(list, pa{f[1], p})
		}
	}
	for i := range list {
		for j := i + 1; j < len(list); j++ {
			if list[j].prio > list[i].prio {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	var archs []string
	for _, x := range list {
		archs = append(archs, x.name)
	}
	return "opkg", append(archs, fallbackArch())
}

func Install(cl *http.Client, r *Result, w io.Writer) error {
	main, err := pick(r, PkgName)
	if err != nil {
		return err
	}
	list := []*Asset{main}
	files, err := fetch(cl, r, list, w)
	defer cleanup(files)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "all packages downloaded, installing\n")
	if err := pkgInstall(files, w); err != nil {
		return err
	}
	fmt.Fprintf(w, "installed v%s\n", r.Latest)
	if err := RemoveOldXray(w); err != nil {
		fmt.Fprintf(w, "old Xray add-on not removed: %v\n", err)
	}
	if err := RemoveOldZash(w); err != nil {
		fmt.Fprintf(w, "old Zashboard add-on not removed: %v\n", err)
	}
	return nil
}

func pick(r *Result, name string) (*Asset, error) {
	mgr, archs := PkgManager()
	ext := ".ipk"
	if mgr == "apk" {
		ext = ".apk"
	}
	for _, arch := range append(archs, "all") {
		for i, a := range r.Assets {
			if strings.HasPrefix(a.Name, name+"_") && strings.HasSuffix(a.Name, "_"+arch+ext) {
				return &r.Assets[i], nil
			}
		}
	}
	return nil, fmt.Errorf("release v%s has no %s %s package for %s", r.Latest, name, ext, strings.Join(archs, "/"))
}

var (
	tmpDir     = "/tmp"
	retryPause = 3 * time.Second
)

func fetch(cl *http.Client, r *Result, list []*Asset, w io.Writer) ([]string, error) {
	var sums *Asset
	for i, a := range r.Assets {
		if a.Name == "sha256sums.txt" || a.Name == "sha256sums" {
			sums = &r.Assets[i]
		}
	}
	if sums == nil {
		return nil, fmt.Errorf("release v%s has no sha256sums.txt, refusing to install", r.Latest)
	}
	var total int64
	for _, a := range list {
		total += a.Size
	}
	if free, ok := freeBytes(tmpDir); ok && total > 0 && free < total+4<<20 {
		return nil, fmt.Errorf("not enough free RAM in %s: %d MB free, the download needs about %d MB", tmpDir, free>>20, (total+4<<20)>>20)
	}
	var body []byte
	err := retry(w, "sha256sums.txt", func() error {
		resp, err := cl.Get(sums.URL)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		body, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return err
	})
	if err != nil {
		return nil, err
	}
	var files []string
	for _, a := range list {
		want := ""
		for _, line := range strings.Split(string(body), "\n") {
			f := strings.Fields(line)
			if len(f) == 2 && strings.TrimPrefix(f[1], "*") == a.Name {
				want = strings.ToLower(f[0])
			}
		}
		if want == "" {
			return files, fmt.Errorf("sha256sums.txt has no line for %s, refusing to install", a.Name)
		}
		dst := filepath.Join(tmpDir, filepath.Base(a.Name))
		fmt.Fprintf(w, "downloading %s (%d KB)\n", a.Name, a.Size>>10)
		var sum string
		err := retry(w, a.Name, func() error {
			var err error
			sum, err = download(cl, a.URL, dst)
			if err == nil && sum != want {
				os.Remove(dst)
				err = fmt.Errorf("SHA256 mismatch (got %s, want %s)", sum, want)
			}
			return err
		})
		if err != nil {
			return files, err
		}
		files = append(files, dst)
		fmt.Fprintf(w, "SHA256 OK %s\n", a.Name)
	}
	return files, nil
}

func retry(w io.Writer, what string, f func() error) error {
	var err error
	for try := 1; try <= 3; try++ {
		if err = f(); err == nil {
			return nil
		}
		if try < 3 {
			fmt.Fprintf(w, "%s: %v, retrying (%d/3)\n", what, err, try+1)
			time.Sleep(retryPause)
		}
	}
	return fmt.Errorf("%s: %v", what, err)
}

func cleanup(files []string) {
	for _, f := range files {
		os.Remove(f)
	}
}

var runPkg = func(w io.Writer, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = w, w
	return cmd.Run()
}

func pkgInstall(files []string, w io.Writer) error {
	mgr, _ := PkgManager()
	var err error
	if mgr == "apk" {
		err = runPkg(w, "apk", append([]string{"add", "--allow-untrusted"}, files...)...)
	} else {
		err = runPkg(w, "opkg", append([]string{"install"}, files...)...)
	}
	if err != nil {
		return fmt.Errorf("%s failed: %v", mgr, err)
	}
	return nil
}

func download(cl *http.Client, url, dst string) (string, error) {
	resp, err := cl.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 64<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fallbackArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64"
	case "mipsle":
		return "mipsel_24kc"
	case "mips":
		return "mips_24kc"
	case "arm":
		return "arm_cortex-a7"
	}
	return "aarch64_generic"
}
