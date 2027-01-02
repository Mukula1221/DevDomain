// Package webtext 是改掉回應的內容時要用的：哪些是文字、改過之後哪些標頭就不對了。
package webtext

import (
	"net/http"
	"slices"
	"strings"
)

// Is 是不是文字類的內容。
func Is(contentType string) bool {
	kind, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	kind = strings.TrimSpace(kind)
	return strings.HasPrefix(kind, "text/") || strings.HasSuffix(kind, "+json") || strings.HasSuffix(kind, "+xml") ||
		slices.Contains([]string{"application/json", "application/javascript", "application/x-javascript", "application/ecmascript", "application/xml", "application/x-ndjson", "application/graphql", "application/x-www-form-urlencoded"}, kind)
}

// 內容換過之後就不對的標頭。留著 Etag 的話，改了規則瀏覽器還是用舊的。
var aboutContent = []string{"Content-Length", "Etag", "Last-Modified", "Accept-Ranges", "Content-Md5", "Digest", "Content-Digest", "Repr-Digest"}

// Changed 拿掉內容換過之後就不對的標頭。
func Changed(h http.Header) {
	for _, name := range aboutContent {
		delete(h, name)
	}
}
