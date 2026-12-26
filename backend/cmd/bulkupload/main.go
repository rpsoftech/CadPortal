// Command bulkupload adds designs, their sizes and their photos to a CAD portal from a CSV file and
// a folder of photos, through the portal's own API (the same checks as the Catalog's Import).
//
//	bulkupload -csv designs.csv -photos ./photos            # dry run: shows what would change
//	bulkupload -csv designs.csv -photos ./photos -apply     # makes the changes
//
// CSV headings (any order, capitals do not matter): code, name, category, size, ref_weight_g,
// ref_metal, and optionally photo (the photo's file name, with or without .jpg), locked_alloy (the
// one alloy the design is made in), tags and volume_mm3. A code that is already in the portal is not
// changed except for its size and photos. A row's photos are those named in its photo column, or,
// when that is empty, those named after its code: Ganesh-1-1.jpg, then Ganesh-1-1_2.jpg, ... (JPEG,
// PNG, WebP; capitals do not matter). So a code can change without renaming the photo files. A photo
// whose file name the design already has is skipped, so running it again is safe.
//
// It asks for the portal address, email and password (the password is not shown), or reads
// CADPORTAL_URL, CADPORTAL_EMAIL and CADPORTAL_TOKEN. Nothing is saved.
package main

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"
)

const maxPhotos = 5 // the portal keeps at most 5 photos and videos per design

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type row struct {
	Line       int    `json:"line"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	Category   string `json:"category"`
	Tags       string `json:"tags"`
	VolumeMM3  string `json:"volume_mm3"`
	RefWeightG string `json:"ref_weight_g"`
	RefMetal   string `json:"ref_metal"`
	size       string
	lock       string // locked_alloy: the one alloy the design is made in
	photo      string // photo: the photo file name to use instead of the code (no extension)
}

type client struct {
	base, token string
	http        *http.Client
	out         io.Writer
}

func run(args []string, stdin io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("bulkupload", flag.ContinueOnError)
	csvPath := fs.String("csv", "", "CSV file with the designs (code, name, category, size, ref_weight_g, ref_metal)")
	photos := fs.String("photos", "", "folder with photos named after design codes (Ganesh-1-1.jpg, Ganesh-1-1_2.jpg)")
	apply := fs.Bool("apply", false, "make the changes; without it nothing is changed")
	portal := fs.String("url", os.Getenv("CADPORTAL_URL"), "portal address, e.g. https://cadportal-staging.example.com")
	email := fs.String("email", os.Getenv("CADPORTAL_EMAIL"), "your portal email")
	pause := fs.Duration("pause", 300*time.Millisecond, "pause between uploads")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *csvPath == "" && *photos == "" {
		fs.Usage()
		return errors.New("give -csv, -photos or both")
	}
	in := bufio.NewReader(stdin)
	if *portal == "" {
		*portal = ask(in, out, "Portal address: ")
	}
	c := &client{base: strings.TrimRight(strings.TrimSpace(*portal), "/"), http: &http.Client{Timeout: 5 * time.Minute}, out: out}
	if !strings.HasPrefix(c.base, "http://") && !strings.HasPrefix(c.base, "https://") {
		c.base = "https://" + c.base
	}
	if tok := strings.TrimSpace(os.Getenv("CADPORTAL_TOKEN")); tok != "" {
		c.token = tok
	} else {
		if *email == "" {
			*email = ask(in, out, "Email: ")
		}
		fmt.Fprint(out, "Password: ")
		pw, err := readPassword(in)
		fmt.Fprintln(out)
		if err != nil {
			return err
		}
		if err := c.login(*email, pw); err != nil {
			return err
		}
	}

	var rows []row
	if *csvPath != "" {
		var err error
		if rows, err = readCSV(*csvPath); err != nil {
			return err
		}
	}
	files := map[string][]string{} // lower-case code -> photo paths, in name order
	var allPhotos []string
	var unmatchedFiles []string
	if *photos != "" {
		var err error
		if files, allPhotos, err = readPhotos(*photos); err != nil {
			return err
		}
	}
	files, missing := photosByCode(rows, files, allPhotos)
	for _, m := range missing {
		fmt.Fprintf(out, "  line %d (%s): no photo named %s in the folder\n", m.Line, m.Code, m.photo)
	}
	if *apply {
		fmt.Fprintln(out, "Making changes.")
	} else {
		fmt.Fprintln(out, "Dry run: nothing is changed. Run again with -apply to make these changes.")
	}

	// 1. New designs, through the Catalog import (the portal checks every row first).
	known := map[string]*design{}
	var newRows []row
	for _, r := range rows {
		key := strings.ToLower(r.Code)
		if _, seen := known[key]; !seen {
			d, err := c.design(r.Code)
			if err != nil {
				return err
			}
			known[key] = d
		}
		if known[key] == nil {
			newRows = append(newRows, r)
		}
	}
	created := 0
	if len(newRows) > 0 {
		res, err := c.importRows(newRows, !*apply)
		if err != nil {
			return err
		}
		created = res.Designs
		verb := "Would add"
		if *apply {
			verb = "Added"
		}
		fmt.Fprintf(out, "%s %d designs (%d variations).\n", verb, res.Designs, res.Variations)
		if *apply {
			for _, r := range newRows {
				if d, err := c.design(r.Code); err == nil && d != nil {
					known[strings.ToLower(r.Code)] = d
				}
			}
		}
	}

	// 2. Sizes.
	sizes := 0
	for _, r := range rows {
		if r.size == "" {
			continue
		}
		d := known[strings.ToLower(r.Code)]
		if d == nil { // a new design in a dry run
			fmt.Fprintf(out, "  size %s: %s (new design)\n", r.Code, r.size)
			sizes++
			continue
		}
		if d.Size == r.size {
			continue
		}
		fmt.Fprintf(out, "  size %s: %q -> %q\n", d.Code, d.Size, r.size)
		sizes++
		if *apply {
			if err := c.setSize(d, r.size); err != nil {
				fmt.Fprintf(out, "    failed: %v\n", err)
			}
			d.Size = r.size
		}
	}

	// 3. Alloy locks (locked_alloy column).
	locks := 0
	for _, r := range rows {
		if r.lock == "" {
			continue
		}
		d := known[strings.ToLower(r.Code)]
		fmt.Fprintf(out, "  lock %s: made only in %s\n", r.Code, r.lock)
		locks++
		if *apply && d != nil {
			if err := c.setLock(d.ID, r.lock); err != nil {
				fmt.Fprintf(out, "    failed: %v\n", err)
			}
		}
	}

	// 4. Photos.
	uploaded, skipped, failed := 0, 0, 0
	codes := make([]string, 0, len(files))
	for k := range files {
		codes = append(codes, k)
	}
	sort.Strings(codes)
	for _, key := range codes {
		d, ok := known[key]
		if !ok {
			var err error
			if d, err = c.design(key); err != nil {
				return err
			}
			known[key] = d
		}
		if d == nil {
			if *apply || !inRows(rows, key) {
				unmatchedFiles = append(unmatchedFiles, files[key]...)
				continue
			}
			for _, f := range files[key] { // a design this run would add
				fmt.Fprintf(out, "  photo %s: %s (new design)\n", key, filepath.Base(f))
				uploaded++
			}
			continue
		}
		have := map[string]bool{}
		for _, m := range d.Media {
			have[strings.ToLower(m.Filename)] = true
		}
		room := maxPhotos - len(d.Media)
		for _, f := range files[key] {
			name := filepath.Base(f)
			if have[strings.ToLower(name)] {
				skipped++
				continue
			}
			if room <= 0 {
				fmt.Fprintf(out, "  photo %s: %s skipped, the design already has %d photos\n", d.Code, name, maxPhotos)
				skipped++
				continue
			}
			room--
			fmt.Fprintf(out, "  photo %s: %s\n", d.Code, name)
			if !*apply {
				uploaded++
				continue
			}
			if err := c.upload(d.ID, f); err != nil {
				fmt.Fprintf(out, "    failed: %v\n", err)
				failed++
				continue
			}
			uploaded++
			time.Sleep(*pause)
		}
	}
	sort.Strings(unmatchedFiles)
	for _, f := range unmatchedFiles {
		fmt.Fprintf(out, "  no design with the code in %s\n", filepath.Base(f))
	}
	var noPhoto []string
	for _, r := range rows {
		if len(files[strings.ToLower(r.Code)]) == 0 && *photos != "" {
			noPhoto = append(noPhoto, r.Code)
		}
	}
	if len(noPhoto) > 0 {
		fmt.Fprintf(out, "  no photo found for: %s\n", strings.Join(uniq(noPhoto), ", "))
	}
	verb := "would be"
	if *apply {
		verb = "were"
	}
	fmt.Fprintf(out, "\nSummary: %d new designs, %d sizes, %d alloy locks and %d photos %s changed; %d photos already there or no room; %d failed; %d photo files match no design.\n",
		created, sizes, locks, uploaded, verb, skipped, failed, len(unmatchedFiles))
	if failed > 0 {
		return fmt.Errorf("%d uploads failed", failed)
	}
	return nil
}

func ask(in *bufio.Reader, out io.Writer, prompt string) string {
	fmt.Fprint(out, prompt)
	s, _ := in.ReadString('\n')
	return strings.TrimSpace(s)
}

func readPassword(in *bufio.Reader) (string, error) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		return string(b), err
	}
	s, err := in.ReadString('\n')
	if err != nil && s == "" {
		return "", errors.New("no password given")
	}
	return strings.TrimRight(s, "\r\n"), nil
}

func inRows(rows []row, key string) bool {
	for _, r := range rows {
		if strings.EqualFold(r.Code, key) {
			return true
		}
	}
	return false
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[strings.ToLower(s)] {
			seen[strings.ToLower(s)] = true
			out = append(out, s)
		}
	}
	return out
}

// readCSV reads the designs; headings are matched by name. A design code is required on every
// row, because photos are matched to it.
func readCSV(path string) ([]row, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(bufio.NewReader(f))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: no heading row", path)
	}
	col := map[string]int{}
	for i, h := range head {
		h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		col[strings.ReplaceAll(h, " ", "_")] = i
	}
	if _, ok := col["code"]; !ok {
		return nil, fmt.Errorf("%s: the heading row needs a code column (code,name,category,size,ref_weight_g,ref_metal)", path)
	}
	var rows []row
	var problems []string
	line := 1
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line++
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %v", path, line, err)
		}
		get := func(k string) string {
			if i, ok := col[k]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		x := row{Line: line, Code: get("code"), Name: get("name"), Category: get("category"), Tags: get("tags"),
			VolumeMM3: get("volume_mm3"), RefWeightG: get("ref_weight_g"), RefMetal: get("ref_metal"), size: get("size"),
			lock: get("locked_alloy"), photo: photoBase(firstOf(get, "photo", "photo_file", "file_name", "image"))}
		if strings.Join(rec, "") == "" {
			continue
		}
		if x.Code == "" {
			problems = append(problems, fmt.Sprintf("line %d: no code (photos are matched by code)", line))
			continue
		}
		rows = append(rows, x)
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("%s:\n  %s", path, strings.Join(problems, "\n  "))
	}
	return rows, nil
}

// firstOf is the first of the named columns that has a value.
func firstOf(get func(string) string, keys ...string) string {
	for _, k := range keys {
		if v := get(k); v != "" {
			return v
		}
	}
	return ""
}

// photoBase is a photo column's file name without its folder or extension: "photos/IMG_2041.JPG"
// and "IMG_2041" both give "IMG_2041".
func photoBase(v string) string {
	v = strings.TrimSpace(filepath.Base(strings.ReplaceAll(v, "\\", "/")))
	if v == "." || v == "/" {
		return ""
	}
	if ext := filepath.Ext(v); photoExt.MatchString(ext) {
		v = strings.TrimSuffix(v, ext)
	}
	return v
}

var photoExt = regexp.MustCompile(`(?i)^\.(jpe?g|png|webp)$`)

// namedPhotos are the photos for a photo column value: the file with exactly that name, then the
// same name with _2, _3 ... (IMG_2041.jpg, IMG_2041_2.jpg), in that order.
func namedPhotos(all []string, name string) []string {
	type photo struct {
		path string
		n    int
	}
	var ps []photo
	for _, p := range all {
		stem := strings.ToLower(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)))
		switch {
		case stem == name:
			ps = append(ps, photo{p, 0})
		case strings.HasPrefix(stem, name+"_"):
			if n, err := strconv.Atoi(stem[len(name)+1:]); err == nil {
				ps = append(ps, photo{p, n})
			}
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].n < ps[j].n })
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.path
	}
	return out
}

// photosByCode turns the folder's photos into photos per design code: a row with a photo column takes
// the photos of that name; a row without one, the photos named after its code. Photos no row names
// keep their own name as the code, as before. Rows naming a photo that is not in the folder are
// returned.
func photosByCode(rows []row, byName map[string][]string, all []string) (map[string][]string, []row) {
	out := map[string][]string{}
	taken := map[string]bool{} // photo paths a photo column claimed
	var missing []row
	for _, r := range rows {
		if r.photo == "" {
			continue
		}
		fs := namedPhotos(all, strings.ToLower(r.photo))
		if len(fs) == 0 {
			missing = append(missing, r)
			continue
		}
		out[strings.ToLower(r.Code)] = fs
		for _, f := range fs {
			taken[f] = true
		}
	}
	for name, fs := range byName {
		var left []string
		for _, f := range fs {
			if !taken[f] {
				left = append(left, f)
			}
		}
		if _, has := out[name]; !has && len(left) > 0 {
			out[name] = left
		}
	}
	return out, missing
}

var photoName = regexp.MustCompile(`(?i)^(.+?)(?:_(\d+))?\.(jpe?g|png|webp)$`)

// readPhotos groups the photos in a folder by the design code in their names: Ganesh-1-1.jpg,
// then Ganesh-1-1_2.jpg, Ganesh-1-1_3.jpg.
func readPhotos(dir string) (map[string][]string, []string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var all []string
	type photo struct {
		path string
		n    int
	}
	groups := map[string][]photo{}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		m := photoName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		all = append(all, filepath.Join(dir, e.Name()))
		n, _ := strconv.Atoi(m[2])
		key := strings.ToLower(m[1])
		groups[key] = append(groups[key], photo{filepath.Join(dir, e.Name()), n})
	}
	out := map[string][]string{}
	for k, ps := range groups {
		sort.Slice(ps, func(i, j int) bool { return ps[i].n < ps[j].n })
		for _, p := range ps {
			out[k] = append(out[k], p.path)
		}
	}
	return out, all, nil
}

type design struct {
	ID         int64  `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	CategoryID int64  `json:"category_id"`
	Size       string `json:"size"`
	Tags       []struct {
		ID int64 `json:"id"`
	} `json:"tags"`
	Media []struct {
		Filename string `json:"filename"`
	} `json:"media"`
}

type importResult struct {
	Designs    int `json:"designs"`
	Variations int `json:"variations"`
	Errors     []struct {
		Line    int    `json:"line"`
		Message string `json:"message"`
	} `json:"errors"`
}

// do sends one request, waiting and trying again when the portal asks to slow down.
func (c *client) do(method, path, contentType string, body []byte) (*http.Response, []byte, error) {
	for try := 0; ; try++ {
		req, err := http.NewRequest(method, c.base+path, bytes.NewReader(body))
		if err != nil {
			return nil, nil, err
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, nil, err
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests && try < 5 {
			wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			if wait <= 0 {
				wait = 5
			}
			fmt.Fprintf(c.out, "  the portal asked to slow down; waiting %d s\n", wait)
			time.Sleep(time.Duration(wait) * time.Second)
			continue
		}
		return resp, data, nil
	}
}

func apiError(resp *http.Response, data []byte) error {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error != "" {
		return fmt.Errorf("%d: %s", resp.StatusCode, e.Error)
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 200 {
		s = s[:200]
	}
	return fmt.Errorf("%d: %s", resp.StatusCode, s)
}

func (c *client) login(email, password string) error {
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	resp, data, err := c.do("POST", "/api/v1/auth/login", "application/json", body)
	if err != nil {
		return fmt.Errorf("cannot reach the portal: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sign-in failed: %w", apiError(resp, data))
	}
	var t struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(data, &t) != nil || t.Token == "" {
		return errors.New("sign-in failed: the portal sent no token")
	}
	c.token = t.Token
	return nil
}

// design fetches a design by code, capitals not counting, or nil when there is none.
func (c *client) design(code string) (*design, error) {
	d, err := c.designExact(code)
	if d != nil || err != nil {
		return d, err
	}
	// The portal's address for a design needs the code as stored; find it with capitals not counting.
	resp, data, err := c.do("GET", "/api/v1/designs?limit=20&q="+url.QueryEscape(code), "", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search %s: %w", code, apiError(resp, data))
	}
	var list []struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(data, &list)
	for _, x := range list {
		if strings.EqualFold(x.Code, code) && x.Code != code {
			return c.designExact(x.Code)
		}
	}
	return nil, nil
}

func (c *client) designExact(code string) (*design, error) {
	resp, data, err := c.do("GET", "/api/v1/designs/"+url.PathEscape(code), "", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("design %s: %w", code, apiError(resp, data))
	}
	var d design
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("design %s: %w", code, err)
	}
	return &d, nil
}

func (c *client) importRows(rows []row, dryRun bool) (importResult, error) {
	body, _ := json.Marshal(map[string]any{"dry_run": dryRun, "rows": rows})
	resp, data, err := c.do("POST", "/api/v1/designs/import", "application/json", body)
	if err != nil {
		return importResult{}, err
	}
	var res importResult
	_ = json.Unmarshal(data, &res)
	if len(res.Errors) > 0 {
		var b strings.Builder
		b.WriteString("the portal refused the new designs; nothing was added:")
		for _, e := range res.Errors {
			fmt.Fprintf(&b, "\n  line %d: %s", e.Line, e.Message)
		}
		return res, errors.New(b.String())
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return res, fmt.Errorf("import: %w", apiError(resp, data))
	}
	return res, nil
}

func (c *client) setSize(d *design, size string) error {
	tags := make([]int64, 0, len(d.Tags))
	for _, t := range d.Tags {
		tags = append(tags, t.ID)
	}
	body, _ := json.Marshal(map[string]any{"name": d.Name, "category_id": d.CategoryID, "tag_ids": tags, "size": size})
	resp, data, err := c.do("PUT", "/api/v1/designs/"+strconv.FormatInt(d.ID, 10), "application/json", body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return apiError(resp, data)
	}
	return nil
}

func (c *client) setLock(designID int64, metalCode string) error {
	body, _ := json.Marshal(map[string]string{"metal_code": metalCode})
	resp, data, err := c.do("PUT", "/api/v1/designs/"+strconv.FormatInt(designID, 10)+"/alloy-lock", "application/json", body)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNotFound && !strings.Contains(string(data), "{") {
		return errors.New("this portal version has no alloy lock yet")
	}
	if resp.StatusCode != http.StatusOK {
		return apiError(resp, data)
	}
	return nil
}

func (c *client) upload(designID int64, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, f); err != nil {
		return err
	}
	mw.Close()
	resp, data, err := c.do("POST", "/api/v1/designs/"+strconv.FormatInt(designID, 10)+"/media", mw.FormDataContentType(), buf.Bytes())
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return apiError(resp, data)
	}
	return nil
}
