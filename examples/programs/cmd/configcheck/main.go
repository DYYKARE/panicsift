// Command configcheck stops with log.Fatal when a setting is missing, the
// way many services do at startup. It never panics.
package main

import (
	"log"
	"os"
)

func main() {
	url := os.Getenv("ORDERS_DATABASE_URL")
	if url == "" {
		log.Fatal("config: ORDERS_DATABASE_URL is not set")
	}
	log.Printf("connecting to %s", url)
}
