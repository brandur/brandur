package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"text/template"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/xerrors"
)

func main() {
	ctx := context.Background()
	var readmeData READMEData

	{
		errGroup, ctx := errgroup.WithContext(ctx)
		errGroup.SetLimit(10)

		//
		// Articles
		//
		errGroup.Go(func() error {
			var err error
			readmeData.Articles, err = getAtomFeedEntries(ctx, baseURL+"/articles.atom")
			return err
		})

		//
		// Atoms
		//
		errGroup.Go(func() error {
			var err error
			readmeData.Atoms, err = getAtomFeedEntries(ctx, baseURL+"/atoms.atom")
			if err != nil {
				return err
			}

			// Atoms are untitled (their feed titles are only an opaque ID), so
			// use a truncated excerpt of their content instead. Those without
			// any text (e.g. only a photo) keep their original title.
			for _, entry := range readmeData.Atoms {
				if text := htmlToText(entry.Content); text != "" {
					entry.Title = truncate(text, atomMaxLength)
				}
			}

			return nil
		})

		//
		// Fragments
		//
		errGroup.Go(func() error {
			var err error
			readmeData.Fragments, err = getAtomFeedEntries(ctx, baseURL+"/fragments.atom")
			return err
		})

		//
		// Nanoglyphs
		//
		errGroup.Go(func() error {
			var err error
			readmeData.Nanoglyphs, err = getAtomFeedEntries(ctx, baseURL+"/nanoglyphs.atom")
			if err != nil {
				return err
			}

			// Massage titles slightly to remove the leading "Nanoglyph"
			for _, entry := range readmeData.Nanoglyphs {
				entry.Title = strings.Replace(entry.Title, "Nanoglyph ", "", 1)
			}

			return nil
		})

		//
		// Sequences
		//
		errGroup.Go(func() error {
			var err error
			readmeData.Sequences, err = getAtomFeedEntries(ctx, baseURL+"/sequences.atom")
			return err
		})

		if err := errGroup.Wait(); err != nil {
			fail(err)
		}
	}

	err := renderTemplateToStdout(&readmeData)
	if err != nil {
		fail(err)
	}
}

//////////////////////////////////////////////////////////////////////////////
//
//
//
// Private
//
//
//
//////////////////////////////////////////////////////////////////////////////

const baseURL = "https://brandur.org"

// Maximum length in characters of an atom's excerpt, not including ellipsis.
const atomMaxLength = 100

// A backoff schedule for when and how often to retry failed HTTP requests. The
// first element is the time to wait after the first failure, the second the
// time to wait after the second failure, etc. After reaching the last element,
// retries stop and the request is considered failed.
var backoffSchedule = []time.Duration{
	1 * time.Second,
	3 * time.Second,
	10 * time.Second,
}

var localLocation = mustLocation("America/Los_Angeles")

var htmlTagRE = regexp.MustCompile(`<[^>]*>`)

var markdownEscaper = strings.NewReplacer(
	`\`, `\\`,
	"`", "\\`",
	`*`, `\*`,
	`_`, `\_`,
	`[`, `\[`,
	`]`, `\]`,
	`~`, `\~`,
)

// Feed represents an Atom feed. Used for deserializing XML.
type Feed struct {
	XMLName xml.Name `xml:"feed"`

	Entries []*Entry `xml:"entry"`
	Title   string   `xml:"title"`
}

// Entry represents an entry in an Atom feed. Used for deserializing XML.
type Entry struct {
	Link struct {
		Href string `xml:"href,attr"`
	} `xml:"link"`
	Content   string    `xml:"content"`
	Summary   string    `xml:"summary"`
	Title     string    `xml:"title"`
	Published time.Time `xml:"published"`
}

// READMEData is a struct containing all the information necessary to render a
// new version of `README.md`.
type READMEData struct {
	Articles   []*Entry
	Atoms      []*Entry
	Fragments  []*Entry
	Nanoglyphs []*Entry
	Sequences  []*Entry
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "Error during execution:\n%v\n", err)
	os.Exit(1)
}

func formatTimeLocal(t time.Time) string {
	return t.In(localLocation).Format("January 2, 2006")
}

func getAtomFeedEntries(ctx context.Context, url string) ([]*Entry, error) {
	resp, body, err := getURLDataWithRetries(ctx, url) //nolint:bodyclose
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, xerrors.Errorf("non-200 status code fetching URL '%s': %v",
			url, string(body))
	}

	var feed Feed

	err = xml.Unmarshal(body, &feed)
	if err != nil {
		return nil, xerrors.Errorf("error unmarshaling Atom feed XML: %w", err)
	}

	return feed.Entries, nil
}

// Gets data at a URL. Connects and reads the entire response string, but
// notably does not check for problems with bad status codes.
func getURLData(ctx context.Context, url string) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, xerrors.Errorf("error creating request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, nil, xerrors.Errorf("error fetching URL '%s': %w", url, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, xerrors.Errorf("error reading response body from URL '%s': %w", url, err)
	}

	return resp, body, nil
}

func getURLDataWithRetries(ctx context.Context, url string) (*http.Response, []byte, error) {
	var body []byte
	var err error
	var resp *http.Response

	for _, backoff := range backoffSchedule {
		resp, body, err = getURLData(ctx, url)

		if err == nil {
			break
		}

		fmt.Fprintf(os.Stderr, "Request error: %+v\n", err)
		fmt.Fprintf(os.Stderr, "Retrying in %v\n", backoff)
		time.Sleep(backoff)
	}

	// All retries failed
	if err != nil {
		return nil, nil, err
	}

	return resp, body, nil
}

// Strips HTML down to plain text on a single line. Only suitable for trusted,
// well-formed HTML like that from our own feeds.
func htmlToText(s string) string {
	s = html.UnescapeString(htmlTagRE.ReplaceAllString(s, ""))
	return strings.Join(strings.Fields(s), " ")
}

// Escapes characters that Markdown would otherwise interpret as inline
// formatting.
func markdownEscape(s string) string {
	return markdownEscaper.Replace(s)
}

func mustLocation(locationName string) *time.Location {
	locatio, err := time.LoadLocation(locationName)
	if err != nil {
		panic(err)
	}
	return locatio
}

func renderTemplateToStdout(readmeData *READMEData) error {
	readmeTemplate := template.Must(
		template.New("").Funcs(template.FuncMap{
			"FormatTimeLocal": formatTimeLocal,
			"HTMLEscape":      template.HTMLEscapeString,
			"MarkdownEscape":  markdownEscape,
		}).ParseFiles("README.md.tmpl"),
	)

	err := readmeTemplate.ExecuteTemplate(os.Stdout, "README.md.tmpl", readmeData)
	if err != nil {
		return xerrors.Errorf("error rendering README.md template: %w", err)
	}

	return nil
}

// Truncates a string to a maximum number of characters, preferring to break
// between words, and adding an ellipsis if anything was cut.
func truncate(s string, maxLength int) string {
	runes := []rune(s)
	if len(runes) <= maxLength {
		return s
	}

	truncated := string(runes[:maxLength])

	// Back up to the last full word unless the cut already landed on one.
	if runes[maxLength] != ' ' {
		if i := strings.LastIndex(truncated, " "); i > 0 {
			truncated = truncated[:i]
		}
	}

	return strings.TrimRight(truncated, " .,:;—-") + "…"
}
