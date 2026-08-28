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
	"strconv"
	"strings"
	"time"
)

const BrowserHelp = `feather browser [--tab ID] <command>

  Pages
    open URL | inspect | eval EXPRESSION | screenshot FILE
    back | forward | reload | key KEY

  Marks — operate a page without guessing selectors
    annotate            number every operable element and draw the numbers on it
    click N             press mark N            (click CSS also works)
    type N TEXT         type into mark N        (type CSS TEXT also works)
    unannotate          take the numbers back off

  Instances — this agent can hold several pages at once
    new [URL]           open another and make it current
    list                what is open, and which is current
    select ID           point later commands at that one
    close [ID]          close one; the rest keep running
    --tab ID CMD        run one command against one instance

  Notes — feedback shared with the sidebar
    pick X Y           inspect the element at viewport coordinates
    notes               read this instance's notes
    note X Y TEXT       add feedback at viewport coordinates
    note-update ID TEXT edit a note
    note-delete ID      remove a note

  request JSON          structured scroll, pointer, text, key, resize, dialog
  guide                 the longer version of this

Examples
  feather browser open https://example.com
  feather browser annotate
  feather browser click 3
  feather browser new https://docs.example.com
  feather browser --tab t1 screenshot before.png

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

	// --tab picks the instance before the command names the work.
	req := Request{}
	for len(args) >= 2 && (args[0] == "--tab" || args[0] == "-t") {
		req.Tab = args[1]
		args = args[2:]
	}
	if len(args) == 0 {
		return fmt.Errorf("--tab needs a command after it; run feather browser --help")
	}

	req.Action = args[0]
	arg := func(i int) string {
		if len(args) > i {
			return args[i]
		}
		return ""
	}
	// A bare number is a mark from the last annotate; anything else is CSS.
	target := func(text string) {
		if n, e := strconv.Atoi(strings.TrimSpace(text)); e == nil && n > 0 {
			req.Mark = n
			return
		}
		req.Selector = text
	}

	switch req.Action {
	case "pick":
		if len(args) != 3 {
			return fmt.Errorf("pick requires X Y")
		}
		var err error
		req.X, err = strconv.ParseFloat(arg(1), 64)
		if err != nil {
			return fmt.Errorf("invalid selection X coordinate")
		}
		req.Y, err = strconv.ParseFloat(arg(2), 64)
		if err != nil {
			return fmt.Errorf("invalid selection Y coordinate")
		}
	case "note":
		if len(args) < 4 {
			return fmt.Errorf("note requires X Y TEXT")
		}
		var err error
		req.X, err = strconv.ParseFloat(arg(1), 64)
		if err != nil {
			return fmt.Errorf("invalid note X coordinate")
		}
		req.Y, err = strconv.ParseFloat(arg(2), 64)
		if err != nil {
			return fmt.Errorf("invalid note Y coordinate")
		}
		req.Text = strings.Join(args[3:], " ")
	case "note-update", "note-delete":
		req.Note = arg(1)
		if req.Note == "" {
			return fmt.Errorf("note command requires an ID")
		}
		req.Text = strings.Join(args[2:], " ")
	case "open", "navigate":
		req.URL = arg(1)
		if req.URL == "" {
			return fmt.Errorf("open requires a URL")
		}
	case "new":
		req.URL = arg(1)
	case "select":
		if req.Tab == "" {
			req.Tab = arg(1)
		}
		if req.Tab == "" {
			return fmt.Errorf("select requires an instance id; run feather browser list")
		}
	case "close":
		if req.Tab == "" {
			req.Tab = arg(1)
		}
	case "click":
		if arg(1) == "" {
			return fmt.Errorf("click requires a mark number or a CSS selector")
		}
		target(arg(1))
	case "type":
		if len(args) < 3 {
			return fmt.Errorf("type requires a mark number or CSS, then the text")
		}
		target(arg(1))
		req.Text = strings.Join(args[2:], " ")
	case "eval":
		req.Expression = strings.Join(args[1:], " ")
	case "key":
		req.Key = arg(1)
	case "request":
		if e := json.Unmarshal([]byte(strings.Join(args[1:], " ")), &req); e != nil {
			return e
		}
	case "list", "notes", "annotate", "unannotate", "inspect", "screenshot", "back", "forward", "reload":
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
	if req.Action == "screenshot" && arg(1) != "" {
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
	if req.Action == "list" {
		printTabs(b)
		return nil
	}
	fmt.Println(string(b))
	return nil
}

// printTabs renders list as a table, because the one command whose whole job is
// to be read by a person should not make them parse JSON to read it.
func printTabs(b []byte) {
	var v struct {
		Tabs   []Tab  `json:"tabs"`
		Active string `json:"active"`
	}
	if json.Unmarshal(b, &v) != nil || len(v.Tabs) == 0 {
		fmt.Println(string(b))
		return
	}
	for _, t := range v.Tabs {
		here := "  "
		if t.ID == v.Active {
			here = "* "
		}
		where := t.URL
		if where == "" {
			where = "about:blank"
		}
		line := fmt.Sprintf("%s%-4s %s", here, t.ID, where)
		if t.Title != "" {
			line += "  " + t.Title
		}
		if t.Marks > 0 {
			line += fmt.Sprintf("  [%d marks]", t.Marks)
		}
		if t.Error != "" {
			line += "  !" + t.Error
		}
		fmt.Println(line)
	}
}
