package egress

import (
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
)

// Proxy is an HTTP proxy, plain requests and CONNECT tunnels, for a program that resolves names
// and follows redirects on its own: whatever it asks for, only what control lets through is dialed.
func Proxy(control Control) http.Handler {
	dialer := Dialer(control)
	transport := Transport(control)
	transport.DisableCompression = true
	forward := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			// ReverseProxy drops query fields containing semicolons, invalidating signed URLs.
			r.Out.URL.RawQuery = r.In.URL.RawQuery
		},
		Transport: transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			refuse(w, err)
		},
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			upstream, err := dialer.DialContext(r.Context(), "tcp", r.Host)
			if err != nil {
				refuse(w, err)
				return
			}
			defer upstream.Close()

			client, buffered, err := http.NewResponseController(w).Hijack()
			if err != nil {
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
				return
			}
			defer client.Close()
			if _, err := client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
				return
			}

			done := make(chan struct{}, 2)
			go func() { _, _ = io.Copy(upstream, buffered); done <- struct{}{} }()
			go func() { _, _ = io.Copy(client, upstream); done <- struct{}{} }()
			<-done
			return
		}

		if r.URL.Scheme != "http" || r.URL.Host == "" {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		forward.ServeHTTP(w, r)
	})
}

// refuse answers in a status, never in the dial's own words, which name the address it resolved.
func refuse(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if errors.Is(err, ErrNotPublic) {
		status = http.StatusForbidden
	}
	http.Error(w, http.StatusText(status), status)
}
