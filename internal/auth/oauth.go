package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
)

type OAuth2Strategy struct {
	ClientID string
	Port     int
	PKCE     bool
	Open     func(string) error
}

func nonce() string {
	var data [32]byte
	_, _ = rand.Read(data[:])
	return base64.RawURLEncoding.EncodeToString(data[:])
}

func (o OAuth2Strategy) obtain(ctx context.Context, s Store, _ string) (Credentials, error) {
	if o.ClientID == "" {
		return Credentials{}, errors.New("set NVI_CLIENT_ID or use novi-team login --token - with a Console session")
	}
	if !o.PKCE && s.Secret == "" {
		return Credentials{}, errors.New("legacy OAuth requires a configured client secret")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(o.Port))
	if err != nil {
		return Credentials{}, errors.New("loopback port busy; choose another registered --port")
	}
	defer listener.Close()
	state := nonce()
	redirect := "http://" + listener.Addr().String() + "/callback"
	params := url.Values{"client_id": {o.ClientID}, "redirect_uri": {redirect}, "response_type": {"code"}, "state": {state}, "scope": {"openid profile api balance:read"}}
	verifier := ""
	if o.PKCE {
		verifier = nonce()
		digest := sha256.Sum256([]byte(verifier))
		params.Set("code_challenge_method", "S256")
		params.Set("code_challenge", base64.RawURLEncoding.EncodeToString(digest[:]))
	}
	result := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		q := r.URL.Query()
		if r.Host != listener.Addr().String() || q.Get("state") != state || len(q["state"]) != 1 {
			http.Error(w, "invalid callback", 400)
			return
		}
		code := q.Get("code")
		if q.Get("error") != "" || len(q["code"]) != 1 {
			code = ""
		}
		select {
		case result <- code:
			_, _ = w.Write([]byte("Return to novi-team in your terminal."))
		default:
			http.Error(w, "already received", 409)
		}
	})
	server := http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	if err = o.Open(s.Backend.AuthorizeURL() + "?" + params.Encode()); err != nil {
		return Credentials{}, errors.New("browser unavailable; retry with --no-browser")
	}
	var token b.Token
	select {
	case <-ctx.Done():
		return Credentials{}, errors.New("authorization cancelled or timed out; retry novi-team login")
	case code := <-result:
		if code == "" {
			return Credentials{}, errors.New("authorization denied or incomplete")
		}
		token, err = s.Backend.Exchange(ctx, o.ClientID, s.Secret, code, redirect, verifier)
	}
	return Credentials{Token: token, Method: "oauth", ClientID: o.ClientID}, err
}
