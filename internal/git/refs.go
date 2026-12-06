package git

import (
	"strings"
	"time"
)

// refKind says what sort of name a ref is. The Local and Remote values match branchItem.kind.
type refKind string

const (
	refLocal  refKind = "Local"  // refs/heads/...
	RefRemote refKind = "Remote" // refs/remotes/...
	refTag    refKind = "Tag"    // refs/tags/...
	refOther  refKind = "Other"  // anything else, e.g. refs/stash
)

// gitRef is one named pointer into history: a local branch, a remote-tracking branch, or a tag.
type GitRef struct {
	fullName string // e.g. "refs/remotes/origin/main"
	Name     string // short form, e.g. "origin/main"
	Kind     refKind
	Remote   string // remote branches only, e.g. "origin"

	hash    string    // the object the ref points at (a tag object for annotated tags)
	Target  string    // the commit it ultimately points at
	Date    time.Time // commit date, or the tag date for annotated tags
	Subject string    // commit subject, or the tag message's first line

	current  bool         // HEAD is this branch
	Symref   string       // set when the ref is an alias, e.g. origin/HEAD -> refs/remotes/origin/main
	tracking trackingInfo // local branches only

	Annotated bool   // annotated tags carry their own author and message
	tagger    Person // annotated tags only
}

// gitRefFields is the for-each-ref layout read by parseGitRefs, one ref per line with NUL
// between fields. The subject comes last; Git keeps it on one line.
var gitRefFields = []string{
	"%(refname)", "%(refname:short)", "%(objectname)", "%(objecttype)", "%(*objectname)",
	"%(creatordate:iso-strict)", "%(HEAD)", "%(symref)", "%(upstream:short)", "%(upstream:track)",
	"%(taggername)", "%(taggeremail)", "%(taggerdate:iso-strict)", "%(contents:subject)",
}

// gitRefFormat is the --format value for gitRefFields.
var gitRefFormat = strings.Join(gitRefFields, "%00")

// parseGitRefs reads for-each-ref output produced with gitRefFormat.
func parseGitRefs(raw string) []GitRef {
	var refs []GitRef
	for _, line := range strings.Split(raw, "\n") {
		p := strings.SplitN(strings.TrimRight(line, "\r"), "\x00", len(gitRefFields))
		if len(p) < len(gitRefFields) || p[0] == "" {
			continue
		}
		r := GitRef{
			fullName:  p[0],
			Name:      p[1],
			hash:      p[2],
			target:    p[2],
			date:      parseGitTime(p[5]),
			current:   p[6] == "*",
			Symref:    p[7],
			annotated: p[3] == "tag",
			subject:   p[13],
		}
		// %(*objectname) is the commit an annotated tag points at; empty for everything else.
		if p[4] != "" {
			r.target = p[4]
		}
		switch {
		case strings.HasPrefix(r.fullName, "refs/heads/"):
			r.Kind = refLocal
			r.tracking.upstream = p[8]
			r.tracking.ahead, r.tracking.behind, r.tracking.gone = parseUpstreamTrack(p[9])
		case strings.HasPrefix(r.fullName, "refs/remotes/"):
			r.Kind = RefRemote
			r.Remote, _, _ = strings.Cut(strings.TrimPrefix(r.fullName, "refs/Remotes/"), "/")
		case strings.HasPrefix(r.fullName, "refs/tags/"):
			r.Kind = refTag
		default:
			r.Kind = refOther
		}
		if r.annotated {
			r.tagger = Person{Name: p[10], Email: strings.Trim(p[11], "<>"), When: parseGitTime(p[12])}
		}
		refs = append(refs, r)
	}
	return refs
}

// listRefs lists refs matching the given patterns (e.g. "refs/heads", "refs/tags"; none means
// all refs), newest first.
func ListRefs(root string, patterns ...string) ([]GitRef, bool) {
	args := append([]string{"for-each-ref", "--sort=-creatordate", "--format=" + gitRefFormat}, patterns...)
	out, ok := Git(root, args...)
	if !ok {
		return nil, false
	}
	return parseGitRefs(out), true
}

// listTags lists tags, newest first.
func ListTags(root string) ([]GitRef, bool) {
	return ListRefs(root, "refs/tags")
}

// branchName is the name without the Remote, e.g. "feature/x" for "origin/feature/x".
func (r GitRef) branchName() string {
	if r.Kind == RefRemote && r.Remote != "" {
		return strings.TrimPrefix(r.Name, r.Remote+"/")
	}
	return r.Name
}

// toBranchItem converts a branch ref into the model the branch and switch pickers use.
func (r GitRef) ToBranchItem() BranchItem {
	return BranchItem{ref: r.Name, Name: r.branchName(), Kind: string(r.Kind), date: r.date, current: r.current}
}
