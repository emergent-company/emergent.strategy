package ui

import (
	"net/url"
	"strings"
)

// GithubTreeURL links to a directory of a repository on GitHub. An empty
// branch means the repository's default branch, which GitHub resolves from
// HEAD, so no branch name is guessed.
func GithubTreeURL(repo, branch, dir string) string {
	ref := branch
	if ref == "" {
		ref = "HEAD"
	}
	return "https://github.com/" + repo + "/tree/" + escapePath(ref) + "/" + escapePath(dir)
}

// escapePath escapes each segment of a slash-separated path, keeping the
// slashes, so branch names such as feature/x stay readable in the URL.
func escapePath(p string) string {
	segs := strings.Split(strings.Trim(p, "/"), "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}
