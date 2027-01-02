package catalog

import (
	"html/template"
	"net/url"
	"path/filepath"
	"strings"
)

// Build a file URL from an absolute filesystem path. A Windows share uses
// the server as the authority, while drive paths need a leading slash.
func OriginalURL(absolute string) template.URL {
	path := filepath.ToSlash(absolute)
	if unc, ok := strings.CutPrefix(path, "//?/UNC/"); ok {
		path = "//" + unc
	} else {
		path = strings.TrimPrefix(path, "//?/")
	}
	u := url.URL{Scheme: "file"}
	if unc, ok := strings.CutPrefix(path, "//"); ok {
		host, rest, _ := strings.Cut(unc, "/")
		u.Host, u.Path = host, "/"+rest
	} else if strings.HasPrefix(path, "/") {
		u.Path = path
	} else {
		u.Path = "/" + path
	}
	// Only the fixed file scheme above is trusted. URL.String encodes the path
	// and html/template still escapes the result for the href attribute.
	return template.URL(u.String())
}

// Resolve links from the HTML file's directory. The same tree may be
// mounted under another drive letter, an SMB share or a private HTTP root.
func originalLink(dir, absolute string) template.URL {
	rel, err := filepath.Rel(dir, absolute)
	if err != nil {
		// Different Windows drives or UNC shares have no relative path.
		return OriginalURL(absolute)
	}
	u := url.URL{Path: filepath.ToSlash(rel)}
	return template.URL(u.String())
}
