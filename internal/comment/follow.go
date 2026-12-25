package comment

import (
	"context"
	"slices"
	"strings"
)

// Version is one version of a file. The zero Version is that of no file.
type Version struct {
	There bool
	// Unread tells that the text is left out, as of a binary or a huge file.
	Unread bool
	Text   string
}

// Text is the version of a file with this text.
func Text(s string) Version { return Version{There: true, Text: s} }

// File is a file as it is now, in the two versions a view compares. One that
// is the same in both has them equal.
type File struct {
	Path string
	// From is what it was called before, when it was renamed.
	From     string
	Old, New Version
}

// Now is how things are now, which is what comments are followed to.
type Now struct {
	View  View
	Files []File
}

// Missing are the files to add to n so that all of items can be followed: they
// have comments, and are not among those that changed. Add each as it is in
// the working tree, or without a version when it is not there.
func (n Now) Missing(items []Item) []string {
	k := n.known()
	var out []string
	for _, i := range items {
		if !i.follows(n.View) {
			continue
		}
		for _, p := range i.names() {
			_, given := k.byPath[p]
			_, renamed := k.byFrom[p]
			if !given && !renamed {
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

type known struct{ byPath, byFrom map[string]*File }

func (n Now) known() known {
	k := known{make(map[string]*File, len(n.Files)), map[string]*File{}}
	for i := range n.Files {
		f := &n.Files[i]
		k.byPath[f.Path] = f
		if f.From != "" {
			k.byFrom[f.From] = f
		}
	}
	return k
}

// follows tells whether files as v has them tell where i is. The versions that
// commits have never change, and are not the file as it is now either. A line
// that was deleted is in the version that one view compares with, and no other
// view has that.
func (i Item) follows(v View) bool {
	return v.Scope != Commits && (i.Code.View == v || i.Code.Now())
}

// sight is a Now to look files up in.
type sight struct {
	view View
	known
}

func sightsOf(ns []Now) []sight {
	out := make([]sight, len(ns))
	for i, n := range ns {
		out[i] = sight{n.View, n.known()}
	}
	return out
}

// sightFor is the one of sights that tells where i is, or nil. The view it was
// written in is the only one that has its deleted lines. For lines of the file
// as it is now any view does that has it, and the first one is taken.
func sightFor(sights []sight, i Item) *sight {
	var any *sight
	for n := range sights {
		s := &sights[n]
		if !i.follows(s.view) {
			continue
		}
		if i.Code.View == s.view {
			return s
		}
		if any == nil {
			any = s
		}
	}
	return any
}

// Untold are those of items that no one of nows can tell of. Follow leaves them
// where they are, though their lines may be others by now. Comments on commits
// are never among them: what they are on does not change.
func Untold(items []Item, nows ...Now) []Item {
	return slices.DeleteFunc(slices.Clone(items), func(i Item) bool {
		return i.Code.View.Scope == Commits ||
			slices.ContainsFunc(nows, func(n Now) bool { return i.follows(n.View) })
	})
}

// names is what the file of i may be called now, the likeliest first. A name
// it had since then is of use when it was renamed and that was committed:
// nothing tells of the renaming any more.
func (i Item) names() []string {
	var out []string
	for _, p := range []string{i.Code.Path, i.Code.From, i.Place.Path} {
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// Places is where the comments went, for Set.Move.
type Places struct{ byID map[string]place }

// Drop leaves out where these comments went, so that Move does not touch them.
func (p Places) Drop(ids ...string) {
	for _, id := range ids {
		delete(p.byID, id)
	}
}

type place struct {
	code *Code // what was followed
	Place
}

// Follow finds where items are in the files as they are now. It depends on
// nothing but its arguments, and changes none.
//
// One Now is enough for the comments that its view shows. For all of them there
// have to be as many as they were written in, but for Commits: a deleted line is
// looked for in the version its own view compares with, and stays where it was
// when that is not among nows. Were it looked for in another, it would be stale
// only because of what is on the screen.
//
// Each comment is followed from the version of the file it was written on, as
// Git follows a line, by what changed around it: a line that only moved takes
// its comment with it. Looking for the same text instead would take a comment
// on a "}" to any other. So a comment that was stale is not any more when its
// lines are back.
//
// A comment stays where it was when no Now has its file. The error is the
// cause of the end of ctx, and there is no other.
func Follow(ctx context.Context, items []Item, nows ...Now) (Places, error) {
	sights, t := sightsOf(nows), tracks{}
	out := Places{make(map[string]place, len(items))}
	for _, i := range items {
		if ctx.Err() != nil {
			return Places{}, context.Cause(ctx)
		}
		at := i.Place
		if s := sightFor(sights, i); s != nil {
			at = i.in(s.known, s.view, t)
		}
		out.byID[i.ID] = place{i.Code, at}
	}
	return out, nil
}

// in is where i is in the files. The first of its names that has its lines as
// they were is taken, and else the first there is.
func (i Item) in(k known, v View, t tracks) Place {
	var best *Place
	sure := true // that all names were looked at
	for _, name := range i.names() {
		f := k.byPath[name]
		if (f == nil || !i.version(*f).There) && k.byFrom[name] != nil {
			f = k.byFrom[name]
		}
		if f == nil {
			sure = false
			continue
		}
		if !i.version(*f).There {
			continue
		}
		p := i.on(*f, v, t)
		if !p.Stale {
			return p
		}
		if best == nil {
			best = &p
		}
	}
	switch {
	case best != nil:
		return *best
	case !sure:
		return i.Place
	}
	return i.gone(i.Code.Path)
}

func (i Item) gone(path string) Place {
	return Place{Path: path, Range: i.Code.Range(), Stale: true, Gone: true}
}

// version is the one that decides where i is.
func (i Item) version(f File) Version {
	if i.Code.Now() {
		return f.New
	}
	return f.Old
}

// on is where i is in f, which has the version that decides.
func (i Item) on(f File, v View, t tracks) Place {
	to := i.version(f)
	if to.Unread {
		return i.gone(f.Path)
	}
	p := Place{Path: f.Path, Range: i.Place.Range}
	r := i.Code.Range()
	var ok bool
	if !i.Code.Now() {
		p.Old, p.Stale, ok = t.get(i.Code.Old, to.Text).lines(r.Old)
	} else {
		p.New, p.Stale, ok = t.get(i.Code.New, to.Text).lines(r.New)
		if i.Code.View == v && !r.Old.None() {
			// The deleted lines are only an addition here: once the deletion
			// is committed they are in no version, and the comment is as good
			// as before.
			p.Old = Lines{}
			if f.Old.There && !f.Old.Unread {
				if l, stale, _ := t.get(i.Code.Old, f.Old.Text).lines(r.Old); !stale {
					p.Old = l
				}
			}
		}
		if i.Sent != nil && i.Sent.Based && f.Path == i.Code.Path {
			p.Change = t.get(i.Code.New, to.Text).change(r.New)
		}
	}
	if !ok {
		gone := i.gone(f.Path)
		gone.Change = p.Change
		return gone
	}
	return p
}

// tracks are the versions compared so far, by the later one. Many comments are
// on the same few versions. Telling two texts apart takes no time, as they
// nearly always are one string or have two lengths.
type tracks map[int][]*track

func (t tracks) get(from, to string) *track {
	key := len(from) ^ len(to)
	for _, tr := range t[key] {
		if tr.from == from && tr.to == to {
			return tr
		}
	}
	tr := newTrack(from, to)
	t[key] = append(t[key], tr)
	return tr
}

// Moved is what a Follow found, to tell the user of.
type Moved struct {
	// Files are the files with a comment that is elsewhere now or became
	// stale, sorted by path.
	Files []MovedIn
	// Again tells that there are comments that were not among those followed,
	// as they were written since. Run Follow once more.
	Again bool
}

// MovedIn is how many comments of a file went with their lines, and how many
// lost them.
type MovedIn struct {
	Path            string
	Followed, Stale int
}

// Move puts the comments where Follow found them. One that is not on the code
// that was followed any more stays where it is.
func (s *Set) Move(p Places) Moved {
	var m Moved
	in := map[string]*MovedIn{}
	for id, i := range s.items {
		to, ok := p.byID[id]
		if !ok || to.code != i.Code {
			m.Again = true
			continue
		}
		was := i.Place
		i.Place = to.Place
		if i.Code.Now() { // where the deleted lines beside it are is no news
			was.Old = i.Place.Old
		}
		if i.Place == was || i.Place.Stale && was.Stale {
			continue
		}
		f := in[i.Place.Path]
		if f == nil {
			f = &MovedIn{Path: i.Place.Path}
			in[f.Path] = f
		}
		if i.Place.Stale {
			f.Stale++
		} else {
			f.Followed++
		}
	}
	for _, f := range in {
		m.Files = append(m.Files, *f)
	}
	slices.SortFunc(m.Files, func(a, b MovedIn) int { return strings.Compare(a.Path, b.Path) })
	return m
}
