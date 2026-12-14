package main

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// urlScheme is registered by the desktop app (Info.plist CFBundleURLTypes).
// A shared link looks like plumb://open#<trail>, where the fragment is the
// same Trail hash the UI keeps in its own location.
const (
	urlScheme      = "plumb"
	deepLinkAction = "open"
)

var errNotDeepLink = errors.New("not a plumb://open link")

// deepLinkFragment returns the Trail fragment of a plumb://open link, as
// typed (still escaped). An empty fragment means "just bring plumb forward".
func deepLinkFragment(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errNotDeepLink, err)
	}
	if !strings.EqualFold(u.Scheme, urlScheme) || u.Host != deepLinkAction {
		return "", errNotDeepLink
	}
	if u.Path != "" && u.Path != "/" {
		return "", errNotDeepLink
	}
	return u.EscapedFragment(), nil
}

// findDeepLink picks a plumb:// link out of process arguments, which is how
// Windows, Linux and the macOS second-instance relay deliver it.
func findDeepLink(args []string) (string, bool) {
	for _, a := range args {
		if isDeepLinkArg(a) {
			return a, true
		}
	}
	return "", false
}

func isDeepLinkArg(a string) bool {
	prefix := urlScheme + "://"
	return len(a) >= len(prefix) && strings.EqualFold(a[:len(prefix)], prefix)
}
