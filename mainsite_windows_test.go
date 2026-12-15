//go:build windows

package main

import (
	"testing"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

// bindRecorder — окно для теста: только запоминает, что страница получила через Bind.
type bindRecorder struct {
	webview2.WebView
	got map[string]any
}

func (r *bindRecorder) Bind(name string, f any) error {
	r.got[name] = f
	return nil
}

// libView устроено как окно go-webview2: движок лежит в скрытом поле browser.
type libView struct {
	webview2.WebView
	browser any
}

func TestMainChromium(t *testing.T) {
	c := &edge.Chromium{}
	if got := mainChromium(&libView{browser: c}); got != c {
		t.Fatalf("движок окна не найден: %v", got)
	}
	if got := mainChromium(&libView{browser: "не движок"}); got != nil {
		t.Fatalf("в поле не движок: нужно nil, получено %v", got)
	}
	if got := mainChromium(&bindRecorder{}); got != nil {
		t.Fatalf("нет поля browser: нужно nil, получено %v", got)
	}
	if got := mainChromium(guardedView{}); got != nil {
		t.Fatalf("не указатель: нужно nil, получено %v", got)
	}
	if got := mainChromium(nil); got != nil {
		t.Fatalf("нет окна: нужно nil, получено %v", got)
	}
	var none *libView
	if got := mainChromium(none); got != nil {
		t.Fatalf("пустой указатель: нужно nil, получено %v", got)
	}
}

func TestGuardedViewBind(t *testing.T) {
	rec := &bindRecorder{got: map[string]any{}}
	open := false
	var w webview2.WebView = guardedView{WebView: rec, ok: func() bool { return open }}

	off := 0
	w.Bind("qoldauPower", func(a string) { off++ })
	power, ok := rec.got["qoldauPower"].(func(string))
	if !ok {
		t.Fatalf("окну передана функция другого вида: %T", rec.got["qoldauPower"])
	}
	power("off")
	if off != 0 {
		t.Fatal("чужая страница выключила компьютер: функция окна не закрыта")
	}
	open = true
	power("off")
	if off != 1 {
		t.Fatal("страница сервера Qoldau должна пользоваться функциями окна")
	}
}
