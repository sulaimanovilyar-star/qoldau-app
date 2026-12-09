// Создаёт пару ключей для подписи сборок: go run ./tools/keygen <файл-секрета>
// Публичный ключ печатается, его нужно вставить в updater.go (updatePublicKey).
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
)

func main() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(os.Args[1], []byte(base64.StdEncoding.EncodeToString(priv.Seed())), 0o600); err != nil {
		panic(err)
	}
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
}
