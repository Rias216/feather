package browse

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const BrowserHelp = `feather browser <command>
  open URL | inspect | click CSS | type CSS TEXT
  eval EXPRESSION | screenshot FILE | back | forward | reload | close
  key KEY | request JSON | guide
Structured request actions also include text, scroll, pointer, resize and dialog.
Examples: request '{"action":"resize","width":1000,"height":720}'
          request '{"action":"dialog","accept":true}'
Uses this agent's inherited connection. Never include tokens in prompts or URLs.
`

func CLI(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(BrowserHelp)
		return nil
	}
	if args[0] == "guide" {
		fmt.Print(Guide)
		return nil
	}
	req := Request{Action: args[0]}
	arg := func(i int) string {
		if len(args) > i {
			return args[i]
		}
		return ""
	}
	switch req.Action {
	case "open", "navigate":
		req.URL = arg(1)
		if req.URL == "" {
			return fmt.Errorf("open requires a URL")
		}
	case "click":
		req.Selector = arg(1)
	case "type":
		req.Selector = arg(1)
		if len(args) < 3 {
			return fmt.Errorf("type requires CSS and text")
		}
		req.Text = strings.Join(args[2:], " ")
	case "eval":
		req.Expression = strings.Join(args[1:], " ")
	case "key":
		req.Key = arg(1)
	case "request":
		if e := json.Unmarshal([]byte(strings.Join(args[1:], " ")), &req); e != nil {
			return e
		}
	case "inspect", "screenshot", "back", "forward", "reload", "close":
	default:
		return fmt.Errorf("unknown command; run feather browser --help")
	}
	endpoint, token := os.Getenv("FEATHER_BROWSER_URL"), os.Getenv("FEATHER_BROWSER_TOKEN")
	if endpoint == "" || token == "" {
		return fmt.Errorf("no agent browser connection; run this helper inside a Feather terminal")
	}
	u, parseErr := url.Parse(endpoint)
	if parseErr != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		return fmt.Errorf("invalid local browser connection")
	}
	b, _ := json.Marshal(req)
	r, e := http.NewRequest("POST", endpoint+"/action", bytes.NewReader(b))
	if e != nil {
		return e
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(r)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	b, e = io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if e != nil {
		return e
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("browser: %s", strings.TrimSpace(string(b)))
	}
	if args[0] == "screenshot" && arg(1) != "" {
		var v struct {
			Data string `json:"data"`
		}
		if e = json.Unmarshal(b, &v); e != nil {
			return e
		}
		data, e := base64.StdEncoding.DecodeString(v.Data)
		if e != nil {
			return e
		}
		if e = os.WriteFile(arg(1), data, 0o600); e != nil {
			return e
		}
		fmt.Println(arg(1))
		return nil
	}
	fmt.Println(string(b))
	return nil
}
