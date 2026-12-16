package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

func main() {
	var m struct{ Root string }
	json.NewDecoder(os.Stdin).Decode(&m)
	fmt.Fprintln(os.Stderr, "PRIVATE_SENTINEL")
	if m.Root == "timeout" {
		time.Sleep(250 * time.Millisecond)
		return
	}
	if m.Root == "oversize" {
		fmt.Println(strings.Repeat("a", 1<<20))
		return
	}
	if m.Root == "stderr" {
		fmt.Fprintln(os.Stderr, strings.Repeat("s", 1<<20))
	}
	fmt.Println(`{"v":1,"type":"ready","agent_id":"custom.example.fault","version":"1.0.0","identity_version":1,"state_version":1}`)
	if m.Root == "missing" {
		return
	}
	fmt.Println(`{"v":1,"type":"finish"}`)
	if m.Root == "extra" {
		fmt.Println("{}")
	}
	if m.Root == "exit" {
		os.Exit(1)
	}
}
