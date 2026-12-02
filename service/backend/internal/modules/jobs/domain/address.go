package domain

import (
	"net"
	"net/url"
	"slices"
	"strings"
)

// trackingParams are query parameters that only say how someone reached a page; they never
// identify the listing, so the address key leaves them out. Anything else (e.g. a job id in
// ?jk=…) stays.
var trackingParams = []string{
	"gclid", "fbclid", "msclkid", "dclid", "yclid", "igshid", "mc_cid", "mc_eid", "_hsenc", "_hsmi",
	"trk", "trkinfo", "trackingid", "refid", "ref_src", "src_trk", "gh_src",
}

func isTracking(key string) bool {
	key = strings.ToLower(key)
	return strings.HasPrefix(key, "utm_") || slices.Contains(trackingParams, key)
}

// AddressKey is the form an address is compared in when listings are deduplicated: host in lower
// case without a default port, the path without a trailing slash, the query without tracking
// parameters and sorted, no fragment; http and https alike. "" for anything that is not an http
// or https address.
func AddressKey(raw string) string {
	if raw == "" || !IsHTTPURL(raw) {
		return ""
	}
	u, err := url.Parse(trimJS(raw))
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	defaultPort := (scheme == "http" && u.Port() == "80") || (scheme == "https" && u.Port() == "443")
	if port := u.Port(); port != "" && !defaultPort {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	path := u.EscapedPath()
	path = strings.TrimRight(path, "/")
	query := u.Query()
	for key := range query {
		if isTracking(key) {
			delete(query, key)
		}
	}
	key := host + path
	if encoded := query.Encode(); encoded != "" { // Encode sorts by key
		key += "?" + encoded
	}
	return key
}

// AddressKeys are the keys a page is found by: its canonical address and its address.
func AddressKeys(address, canonical string) []string {
	var keys []string
	for _, k := range []string{AddressKey(canonical), AddressKey(address)} {
		if k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// DedupeKey is the key a capture is saved under: its canonical address, else its address.
func DedupeKey(address, canonical string) string {
	if k := AddressKey(canonical); k != "" {
		return k
	}
	return AddressKey(address)
}
