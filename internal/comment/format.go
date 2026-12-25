package comment

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/diff"
)

// format is the version of the form of the file. Raise it for anything added
// to it, and read the ones before: a rexiew leaves a file with a higher number
// alone, while one that only did not know a field would drop it.
//
// 2 added the quote of a comment, 3 what is kept of its sending, and 4 the
// number and the block of that, and the replies. Only the file of those that
// were sent has 3 and more: the other one is as it was, so that a
// rexiew from before can still send what is in it.
const (
	format     = 2
	formatSent = 4
)

// errBroken is a file that cannot be understood. What is wrong with it is not
// told: the errors of the JSON package quote what they found, which can be the
// text of a comment.
var errBroken = errors.New("cannot be read as comments")

// document is what is in the file.
type document struct {
	records []record
	// texts are the versions of files as they are written, by their hash. Many
	// comments are on the same few.
	texts map[string]string
}

// record is a comment with the form it is written in, which is empty until it
// is.
type record struct {
	comment  Comment
	raw      json.RawMessage
	old, new string // the hashes of the versions; empty for none
}

type fileJSON struct {
	Format   int               `json:"format"`
	Worktree anyText           `json:"worktree"`
	Comments []json.RawMessage `json:"comments"`
	Texts    map[string]string `json:"texts"`
}

type commentJSON struct {
	ID      string    `json:"id"`
	Text    anyText   `json:"text"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	View    viewJSON  `json:"view"`
	Path    anyText   `json:"path"`
	From    anyText   `json:"renamed_from,omitempty"`
	Rows    []rowJSON `json:"rows"`
	Old     string    `json:"old_text,omitempty"`
	New     string    `json:"new_text,omitempty"`
	Quote   anyText   `json:"quote,omitempty"`
	Sent    *sentJSON `json:"sent,omitempty"`
}

type sentJSON struct {
	Send    string      `json:"send"`
	At      time.Time   `json:"at"`
	To      anyText     `json:"to"`
	Origin  string      `json:"comment"`
	Based   bool        `json:"based,omitempty"`
	Number  int         `json:"number,omitempty"`
	Block   string      `json:"block,omitempty"`
	Replies []replyJSON `json:"replies,omitempty"`
}

type replyJSON struct {
	Text anyText   `json:"text"`
	At   time.Time `json:"at"`
}

type viewJSON struct {
	Scope Scope   `json:"scope"`
	Base  anyText `json:"base,omitempty"`
	From  string  `json:"from,omitempty"`
	To    string  `json:"to,omitempty"`
}

type rowJSON struct {
	Mark string  `json:"mark"` // as in a patch
	Old  int     `json:"old,omitempty"`
	New  int     `json:"new,omitempty"`
	Text anyText `json:"text"`
}

var marks = map[diff.Kind]string{diff.Same: " ", diff.Deleted: "-", diff.Added: "+"}

// anyText is text that need not be UTF-8, as code, names of files and what is
// pasted can be. JSON has no place for that, and changes such bytes.
type anyText string

type base64JSON struct {
	Base64 []byte `json:"base64"`
}

func (t anyText) MarshalJSON() ([]byte, error) {
	if utf8.ValidString(string(t)) {
		return json.Marshal(string(t))
	}
	return json.Marshal(base64JSON{[]byte(t)})
}

func (t *anyText) UnmarshalJSON(b []byte) error {
	if bytes.HasPrefix(b, []byte("{")) {
		var v base64JSON
		err := json.Unmarshal(b, &v)
		*t = anyText(v.Base64)
		return err
	}
	return json.Unmarshal(b, (*string)(t))
}

// decode reads a file. Comments that known has, by how they are written, are
// taken from there. format is the highest that is understood.
func decode(b []byte, known map[string]record, format int) (*document, error) {
	f, err := decodeFile(b, format)
	if err != nil {
		return nil, err
	}
	d := &document{texts: f.Texts, records: make([]record, len(f.Comments))}
	plain, before := map[string]string{}, map[string]*Code{}
	for _, r := range known {
		if format == formatSent { // where a reply changes a comment, but not its lines
			before[r.comment.ID] = r.comment.Code
		}
		plain[r.old], plain[r.new] = r.comment.Code.Old, r.comment.Code.New
	}
	ids := map[string]bool{}
	for i, raw := range f.Comments {
		r, ok := known[string(raw)]
		if !ok {
			if r, err = d.record(raw, plain); err != nil {
				return nil, err
			}
			// A Set takes another Code for other lines, and has to find them.
			if c := before[r.comment.ID]; c != nil && c.equal(r.comment.Code) {
				r.comment.Code = c
			}
		}
		if ids[r.comment.ID] || (format == formatSent) != (r.comment.Sent != nil) {
			return nil, errBroken
		}
		ids[r.comment.ID] = true
		d.records[i] = r
	}
	return d, nil
}

func decodeFile(b []byte, format int) (fileJSON, error) {
	var f fileJSON
	err := json.Unmarshal(b, &f)
	// In a newer form, the parts can be of any kind.
	if _, other := errors.AsType[*json.UnmarshalTypeError](err); f.Format > format && (err == nil || other) {
		return f, ErrNewer
	}
	if err != nil || f.Format < 1 {
		return f, errBroken
	}
	return f, nil
}

func worktreeOf(b []byte, format int) (string, error) {
	f, err := decodeFile(b, format)
	if err == nil && f.Worktree == "" {
		err = errBroken
	}
	return string(f.Worktree), err
}

// record reads one comment. plain are the versions known by now.
func (d *document) record(raw json.RawMessage, plain map[string]string) (record, error) {
	var j commentJSON
	if json.Unmarshal(raw, &j) != nil || j.ID == "" || j.Path == "" || j.View.Scope == "" || len(j.Rows) == 0 {
		return record{}, errBroken
	}
	c := &Code{
		View: View{j.View.Scope, string(j.View.Base), j.View.From, j.View.To},
		Path: string(j.Path), From: string(j.From),
		Rows: make([]diff.Row, len(j.Rows)),
	}
	for i, r := range j.Rows {
		row := diff.Row{Old: r.Old, New: r.New, Text: string(r.Text)}
		ok := false
		for k, m := range marks {
			if m == r.Mark {
				row.Kind, ok = k, true
			}
		}
		if !ok || (row.Old > 0) != (row.Kind != diff.Added) || (row.New > 0) != (row.Kind != diff.Deleted) {
			return record{}, errBroken
		}
		c.Rows[i] = row
	}
	var err error
	if c.Old, err = d.text(j.Old, plain); err != nil {
		return record{}, err
	}
	if c.New, err = d.text(j.New, plain); err != nil {
		return record{}, err
	}
	if c.View.Scope != Commits {
		if r := c.Range(); r.Old.End > countLines(c.Old) || r.New.End > countLines(c.New) {
			return record{}, errBroken
		}
	}
	var sent *Sent
	if s := j.Sent; s != nil {
		sent = &Sent{Send: s.Send, At: s.At, To: string(s.To), Origin: s.Origin, Based: s.Based, Number: s.Number, Block: s.Block}
		for _, r := range s.Replies {
			sent.Replies = append(sent.Replies, Reply{Text: string(r.Text), At: r.At})
		}
	}
	return record{
		comment: Comment{ID: j.ID, Text: string(j.Text), Created: j.Created, Updated: j.Updated, Code: c, Quote: string(j.Quote), Sent: sent},
		raw:     raw, old: j.Old, new: j.New,
	}, nil
}

func countLines(s string) int {
	n := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

func (d *document) text(hash string, plain map[string]string) (string, error) {
	if hash == "" {
		return "", nil
	}
	if s, ok := plain[hash]; ok {
		return s, nil
	}
	s, err := unpack(d.texts[hash])
	if err != nil || hashOf(s) != hash {
		return "", errBroken
	}
	plain[hash] = s
	return s, nil
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// encode is the file for d. It writes what is not in its written form yet, and
// drops the versions no comment is on any more.
func (d *document) encode(worktree string, format int) ([]byte, error) {
	f := fileJSON{Format: format, Worktree: anyText(worktree), Texts: map[string]string{}}
	// Hashing the same version once is enough.
	var last [2]struct{ text, hash string }
	hash := func(side int, s string) string {
		if s == "" {
			return ""
		}
		if l := &last[side]; l.text != s {
			l.text, l.hash = s, hashOf(s)
		}
		return last[side].hash
	}
	for i := range d.records {
		r := &d.records[i]
		if r.raw == nil {
			r.old, r.new = hash(0, r.comment.Code.Old), hash(1, r.comment.Code.New)
			raw, err := json.Marshal(r.json())
			if err != nil {
				return nil, err
			}
			r.raw = raw
		}
		f.Comments = append(f.Comments, r.raw)
		for hash, s := range map[string]string{r.old: r.comment.Code.Old, r.new: r.comment.Code.New} {
			if hash == "" || f.Texts[hash] != "" {
				continue
			}
			if f.Texts[hash] = d.texts[hash]; f.Texts[hash] == "" {
				packed, err := pack(s)
				if err != nil {
					return nil, err
				}
				f.Texts[hash] = packed
			}
		}
	}
	d.texts = f.Texts
	b, err := json.Marshal(f)
	return append(b, '\n'), err
}

func (r record) json() commentJSON {
	c := r.comment
	j := commentJSON{
		ID: c.ID, Text: anyText(c.Text), Created: c.Created, Updated: c.Updated,
		View: viewJSON{c.Code.View.Scope, anyText(c.Code.View.Base), c.Code.View.From, c.Code.View.To},
		Path: anyText(c.Code.Path), From: anyText(c.Code.From), Old: r.old, New: r.new, Quote: anyText(c.Quote),
		Rows: slices.Grow([]rowJSON(nil), len(c.Code.Rows)),
	}
	if s := c.Sent; s != nil {
		j.Sent = &sentJSON{Send: s.Send, At: s.At, To: anyText(s.To), Origin: s.Origin, Based: s.Based, Number: s.Number, Block: s.Block}
		for _, r := range s.Replies {
			j.Sent.Replies = append(j.Sent.Replies, replyJSON{anyText(r.Text), r.At})
		}
	}
	for _, row := range c.Code.Rows {
		j.Rows = append(j.Rows, rowJSON{marks[row.Kind], row.Old, row.New, anyText(row.Text)})
	}
	return j
}

// pack makes a version of a file small and fit for JSON, whatever bytes it
// has.
func pack(s string) (string, error) {
	var b bytes.Buffer
	z, err := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	if err != nil {
		return "", err
	}
	if _, err := io.WriteString(z, s); err != nil {
		return "", err
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b.Bytes()), nil
}

func unpack(s string) (string, error) {
	z, err := gzip.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(s)))
	if err != nil {
		return "", err
	}
	b, err := io.ReadAll(z)
	return string(b), err
}
