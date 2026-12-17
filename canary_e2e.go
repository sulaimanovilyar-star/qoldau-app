//go:build canarye2e

package main

// Только для проверочной сборки (go build -tags canarye2e): запустить новую версию «у себя» из готового
// файла на этом компьютере — без скачивания с GitHub и без подписи. В рабочую программу не попадает.

import (
	"net/http"
	"os"
)

func init() {
	testRoutes = append(testRoutes, func(mux *http.ServeMux, d func(string, func(http.ResponseWriter, *http.Request, *User))) {
		d("POST /api/canary/e2e-start", func(w http.ResponseWriter, r *http.Request, u *User) {
			var in struct{ Exe, Ver string }
			if readJSON(r, &in) != nil || in.Exe == "" || in.Ver == "" {
				fail(w, 400, "Неверные данные")
				return
			}
			if _, err := os.Stat(in.Exe); err != nil {
				fail(w, 400, err.Error())
				return
			}
			if err := canaryStartWith(in.Exe, in.Ver, u.ID); err != nil {
				fail(w, 500, err.Error())
				return
			}
			writeJSON(w, canaryStatus())
		})
	})
}
