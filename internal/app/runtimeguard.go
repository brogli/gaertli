package app

import "net/http"

// guardRuntime lets only the runtime's own calls reach /wails/runtime: POST
// requests carrying its x-wails-client-id header. Wails' desktop build
// dispatches a call there whatever the method, and reads it from the query
// when the body is empty, so a same-origin image URL or form in shown repo
// content would otherwise call a bound method.
func guardRuntime(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wails/runtime" {
			if r.Method != http.MethodPost {
				w.Header().Set("Allow", http.MethodPost)
				http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
				return
			}
			if r.Header.Get("x-wails-client-id") == "" {
				http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
