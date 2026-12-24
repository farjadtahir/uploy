package transfer

// Files on a cPanel account, over its HTTPS API with an API token. UpLoy uses
// UAPI to upload, list and read, and the older API 2 for what UAPI lacks:
// making folders, renaming and deleting.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

type CPanelOptions struct {
	Host  string
	Port  int // 2083 when zero
	User  string
	Token string
	// Client replaces the HTTPS client in tests.
	Client *http.Client
}

type entry struct {
	size int64
	dir  bool
}

type cpanel struct {
	ctx    context.Context
	base   string
	user   string
	auth   string
	client *http.Client
	lists  map[string]map[string]entry // folder listings, dropped on change
}

// DialCPanel checks that the address and token work.
func DialCPanel(ctx context.Context, o CPanelOptions) (FS, error) {
	if strings.ContainsAny(o.Token, "\r\n") || o.Token == "" {
		return nil, errors.New("the cPanel API token is empty or has a line break")
	}
	if o.Port == 0 {
		o.Port = 2083
	}
	client := http.Client{Timeout: 10 * time.Minute}
	if o.Client != nil {
		client = *o.Client
	}
	// The token must never be sent on to another address.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c := &cpanel{ctx: ctx, base: "https://" + net.JoinHostPort(o.Host, strconv.Itoa(o.Port)), user: o.User,
		auth: "cpanel " + o.User + ":" + o.Token, client: &client, lists: map[string]map[string]entry{}}
	if err := c.uapi("list_files", url.Values{"dir": {"/home/" + o.User}}, nil, "", nil); err != nil {
		var refused *statusError
		if errors.As(err, &refused) {
			return nil, err
		}
		if _, api := err.(apiError); !api { // an API level answer means we are signed in
			return nil, err
		}
	}
	return c, nil
}

type statusError struct{ code int }

func (e *statusError) Error() string {
	if e.code == http.StatusUnauthorized || e.code == http.StatusForbidden {
		return fmt.Sprintf("cPanel refused the sign in (HTTP %d); check the user name and API token", e.code)
	}
	return fmt.Sprintf("cPanel answered with HTTP %d; check the host and port", e.code)
}

// apiError is a request cPanel understood and could not carry out.
type apiError string

func (e apiError) Error() string { return "cPanel: " + string(e) }

func (c *cpanel) send(method, address string, body io.Reader, contentType string, out any) error {
	req, err := http.NewRequestWithContext(c.ctx, method, address, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.auth)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &statusError{res.StatusCode}
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return errors.New("cPanel did not answer with data; check the host and port")
	}
	return nil
}

func (c *cpanel) uapi(function string, q url.Values, body io.Reader, contentType string, data any) error {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	var reply struct {
		Status int             `json:"status"`
		Errors []string        `json:"errors"`
		Data   json.RawMessage `json:"data"`
	}
	if err := c.send(method, c.base+"/execute/Fileman/"+function+"?"+q.Encode(), body, contentType, &reply); err != nil {
		return err
	}
	if reply.Status != 1 {
		return apiError(function + " failed: " + strings.Join(reply.Errors, "; "))
	}
	if data != nil {
		return json.Unmarshal(reply.Data, data)
	}
	return nil
}

// loose reads the numbers that cPanel sends either bare or as text.
type loose int64

func (l *loose) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*l = 0
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	*l = loose(n)
	return err
}

func (c *cpanel) api2(function string, args url.Values) error {
	args.Set("cpanel_jsonapi_user", c.user)
	args.Set("cpanel_jsonapi_apiversion", "2")
	args.Set("cpanel_jsonapi_module", "Fileman")
	args.Set("cpanel_jsonapi_func", function)
	var reply struct {
		Result struct {
			Error string `json:"error"`
			Event struct {
				Result loose `json:"result"`
			} `json:"event"`
			Data []struct {
				Result *loose `json:"result"`
				Err    string `json:"err"`
				Reason string `json:"reason"`
			} `json:"data"`
		} `json:"cpanelresult"`
	}
	err := c.send(http.MethodPost, c.base+"/json-api/cpanel", strings.NewReader(args.Encode()), "application/x-www-form-urlencoded", &reply)
	if err != nil {
		return err
	}
	r := reply.Result
	why := r.Error
	ok := why == "" && r.Event.Result == 1
	for _, d := range r.Data {
		if d.Result != nil && *d.Result == 0 {
			ok, why = false, d.Err+d.Reason
		}
	}
	if !ok {
		return apiError(function + " failed: " + why)
	}
	return nil
}

func (c *cpanel) list(dir string) (map[string]entry, error) {
	if l, ok := c.lists[dir]; ok {
		return l, nil
	}
	var rows []struct {
		File string `json:"file"`
		Type string `json:"type"`
		Size loose  `json:"size"`
	}
	err := c.uapi("list_files", url.Values{"dir": {dir}, "show_hidden": {"1"}}, nil, "", &rows)
	if err != nil {
		// Only call a folder missing when its parent confirms it. Any other
		// failure must not look like an empty server.
		var api apiError
		if errors.As(err, &api) && dir != "/" {
			if parent, perr := c.list(path.Dir(dir)); errors.Is(perr, ErrNotExist) {
				return nil, ErrNotExist
			} else if perr == nil {
				if e, found := parent[path.Base(dir)]; !found || !e.dir {
					return nil, ErrNotExist
				}
			}
		}
		return nil, err
	}
	l := map[string]entry{}
	for _, r := range rows {
		l[r.File] = entry{size: int64(r.Size), dir: r.Type == "dir"}
	}
	c.lists[dir] = l
	return l, nil
}

func (c *cpanel) stat(p string) (entry, error) {
	l, err := c.list(path.Dir(p))
	if err != nil {
		return entry{}, err
	}
	e, ok := l[path.Base(p)]
	if !ok {
		return entry{}, ErrNotExist
	}
	return e, nil
}

func (c *cpanel) changed() { clear(c.lists) }

func (c *cpanel) Size(p string) (int64, error) {
	e, err := c.stat(p)
	return e.size, err
}

func (c *cpanel) Put(p string, r io.Reader) error {
	defer c.changed()
	pr, pw := io.Pipe()
	form := multipart.NewWriter(pw)
	go func() {
		part, err := form.CreateFormFile("file-1", path.Base(p))
		if err == nil {
			_, err = io.Copy(part, r)
		}
		if err == nil {
			err = form.Close()
		}
		pw.CloseWithError(err)
	}()
	defer pr.Close()
	var result struct {
		Succeeded loose `json:"succeeded"`
		Failed    loose `json:"failed"`
		Uploads   []struct {
			Reason string `json:"reason"`
		} `json:"uploads"`
	}
	err := c.uapi("upload_files", url.Values{"dir": {path.Dir(p)}, "overwrite": {"1"}}, pr, form.FormDataContentType(), &result)
	if err != nil {
		return err
	}
	if result.Succeeded != 1 || result.Failed != 0 {
		why := ""
		if len(result.Uploads) > 0 {
			why = result.Uploads[0].Reason
		}
		return apiError("the upload was not accepted: " + why)
	}
	return nil
}

func (c *cpanel) Get(p string, w io.Writer) error {
	if _, err := c.stat(p); err != nil {
		return err
	}
	// Reading the file as ISO-8859-1 gives one character for every byte, so
	// binary files arrive unchanged.
	var result struct {
		Content *string `json:"content"`
	}
	err := c.uapi("get_file_content", url.Values{"dir": {path.Dir(p)}, "file": {path.Base(p)},
		"from_charset": {"ISO-8859-1"}, "to_charset": {"UTF-8"}}, nil, "", &result)
	if err != nil {
		return err
	}
	if result.Content == nil {
		return apiError("the file could not be read")
	}
	raw := make([]byte, 0, len(*result.Content))
	for _, ch := range *result.Content {
		if ch > 0xff {
			return apiError("the server changed the file's encoding, so it cannot be read safely")
		}
		raw = append(raw, byte(ch))
	}
	_, err = w.Write(raw)
	return err
}

// fileop takes a comma separated list, so a comma would name two files.
func single(paths ...string) error {
	for _, p := range paths {
		if strings.Contains(p, ",") {
			return fmt.Errorf("cPanel cannot rename or delete %q because it has a comma; rename the file", p)
		}
	}
	return nil
}

func (c *cpanel) fileop(op, from, to string) error {
	defer c.changed()
	args := url.Values{"op": {op}, "sourcefiles": {from}, "doubledecode": {"0"}}
	if to != "" {
		args.Set("destfiles", to)
	}
	return c.api2("fileop", args)
}

func (c *cpanel) Rename(from, to string) error {
	if err := single(from, to); err != nil {
		return err
	}
	if _, err := c.stat(from); err != nil {
		return err
	}
	err := c.fileop("rename", from, to)
	if err == nil {
		return nil
	}
	// Some servers will not rename over a file. Set it aside first, so that it
	// can be put back.
	if _, serr := c.stat(to); serr != nil {
		return err
	}
	old := to + ".uploy-old"
	_ = c.fileop("unlink", old, "")
	if err := c.fileop("rename", to, old); err != nil {
		return err
	}
	if err := c.fileop("rename", from, to); err != nil {
		_ = c.fileop("rename", old, to)
		return err
	}
	return c.fileop("unlink", old, "")
}

func (c *cpanel) Remove(p string) error {
	if err := single(p); err != nil {
		return err
	}
	if _, err := c.stat(p); err != nil {
		return err
	}
	return c.fileop("unlink", p, "")
}

// Rmdir removes an empty folder.
func (c *cpanel) Rmdir(p string) error { return c.Remove(p) }

func (c *cpanel) Mkdir(p string) error {
	defer c.changed()
	return c.api2("mkdir", url.Values{"path": {path.Dir(p)}, "name": {path.Base(p)}})
}

func (c *cpanel) Close() error { return nil }
