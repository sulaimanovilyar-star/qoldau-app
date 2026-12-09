// Подписывает сборку: go run ./tools/sign <qoldau.exe>
// Секретный ключ берётся из переменной QOLDAU_SIGNING_KEY (base64), рядом появляется qoldau.exe.sig.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

func main() {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("QOLDAU_SIGNING_KEY")))
	if err != nil || len(seed) != ed25519.SeedSize {
		fmt.Fprintln(os.Stderr, "нет или неверный QOLDAU_SIGNING_KEY")
		os.Exit(1)
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), data)
	if err := os.WriteFile(os.Args[1]+".sig", []byte(base64.StdEncoding.EncodeToString(sig)), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("подписано:", os.Args[1]+".sig")
}
