package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"legos-factory/backend/internal/model"
)

const desktopLaunchPath = "/__legos/launch"

type desktopAccess struct {
	addr, origin, launch, cookieName, session string
	used                                      atomic.Bool
	log                                       *slog.Logger
}

func (d *desktopAccess) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Host != d.addr || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != d.origin) {
			d.reject(w, r, http.StatusForbidden, "wrong host or origin")
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/hub/mcp" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == desktopLaunchPath {
			w.Header().Set("Cache-Control", "no-store")
			if !sameCredential(r.URL.Query().Get("launch"), d.launch) || !d.used.CompareAndSwap(false, true) {
				d.reject(w, r, http.StatusUnauthorized, "invalid or spent launch token")
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name: d.cookieName, Value: d.session, Path: "/",
				HttpOnly: true, SameSite: http.SameSiteStrictMode,
			})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		cookie, err := r.Cookie(d.cookieName)
		if err != nil || !sameCredential(cookie.Value, d.session) {
			d.reject(w, r, http.StatusUnauthorized, "invalid desktop session")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (d *desktopAccess) reject(w http.ResponseWriter, r *http.Request, status int, reason string) {
	d.log.Warn("desktop request refused", "method", r.Method, "route", r.URL.Path, "status", status, "reason", reason)
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, http.StatusText(status), status)
}

func sameCredential(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

type Desktop struct {
	application *App
	server      *http.Server
	access      *desktopAccess
	cancel      context.CancelFunc
	done        chan error
}

func StartDesktop(ctx context.Context, cfg model.Config, log *slog.Logger) (*Desktop, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	cfg.Addr = listener.Addr().String()
	cfg.FrontendOrigin = "http://" + cfg.Addr
	application, err := Build(&cfg, log)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	access := &desktopAccess{
		addr: cfg.Addr, origin: cfg.FrontendOrigin, launch: rand.Text(),
		cookieName: "legos_" + rand.Text(), session: rand.Text(), log: log,
	}
	d := &Desktop{
		application: application, access: access, cancel: cancel, done: make(chan error, 1),
		server: &http.Server{
			Handler:           access.wrap(application.Server.Echo),
			ReadHeaderTimeout: 5 * time.Second,
			BaseContext:       func(net.Listener) context.Context { return ctx },
		},
	}
	if err := application.Start(ctx); err != nil {
		_ = listener.Close()
		return nil, errors.Join(err, d.Close())
	}
	go func() {
		err := d.server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		d.done <- err
	}()
	log.Info("desktop ready", "addr", cfg.Addr)
	return d, nil
}

func (d *Desktop) LaunchURL() string {
	return d.access.origin + desktopLaunchPath + "?launch=" + url.QueryEscape(d.access.launch)
}

func (d *Desktop) Done() <-chan error { return d.done }

func (d *Desktop) Close() error {
	d.cancel()
	if chat := d.application.Server.Chat; chat != nil {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 3*time.Second)
		chat.StopAll(stopCtx)
		stopCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := d.server.Shutdown(ctx)
	if err != nil {
		err = errors.Join(err, d.server.Close())
	}
	d.application.Sched.Stop()
	if checks := d.application.Server.Checks; checks != nil {
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer waitCancel()
		done := make(chan struct{})
		go func() { checks.Wait(); close(done) }()
		select {
		case <-done:
		case <-waitCtx.Done():
			err = errors.Join(err, waitCtx.Err())
		}
	}
	return errors.Join(err, d.application.DBCloser())
}
