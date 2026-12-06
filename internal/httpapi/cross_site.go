package httpapi

import (
	"mime"
	"net/http"
)

// refuseCrossSite stops a web page on another site from changing anything
// through the owner's browser. Behind Cosmos the browser is authenticated by a
// cookie and the gateway adds the owner token, so without this check any page
// the owner visits could send a form or a no-cors fetch that arrives
// authenticated.
//
// Two checks, for every method that can change data:
//   - net/http's cross-origin protection: Sec-Fetch-Site (all current
//     browsers), else Origin compared with Host. Safe methods and requests
//     without those headers (Seerr, the built-in addon, scripts) pass.
//   - The three content types a page can send without a CORS preflight (form,
//     multipart, text/plain) are refused: the API takes JSON, a CSV or a ZIP.
func refuseCrossSite(next http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if err := protection.Check(request); err != nil {
			writeError(writer, http.StatusForbidden, "origin_rejected", "requests from another site are refused; use the Media Manager website")
			return
		}
		if changesData(request.Method) && simpleFormContent(request.Header.Get("Content-Type")) {
			writeError(writer, http.StatusUnsupportedMediaType, "json_required", "send the request body as JSON")
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func changesData(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// simpleFormContent reports the content types a browser sends cross-site
// without asking the server first.
func simpleFormContent(contentType string) bool {
	if contentType == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		// A malformed type cannot be one the API accepts either.
		return true
	}
	switch mediaType {
	case "application/x-www-form-urlencoded", "multipart/form-data", "text/plain":
		return true
	}
	return false
}
