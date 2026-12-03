// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Command carnyx-custody makes and shows the Ed25519 keys the custody
// processor signs with.
//
//	carnyx-custody keygen -out custody.pem   # new key, mode 0600
//	carnyx-custody pubkey -key custody.pem   # what to give Papyrus
package main

import (
	"crypto/ed25519"
	"flag"
	"fmt"
	"os"

	"github.com/beaglabs/carnyx/internal/custody"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "keygen":
		fs := flag.NewFlagSet("keygen", flag.ExitOnError)
		out := fs.String("out", "custody.pem", "where to write the private key")
		_ = fs.Parse(os.Args[2:])
		priv, err := custody.WriteKey(*out)
		check(err)
		show(priv)
	case "pubkey":
		fs := flag.NewFlagSet("pubkey", flag.ExitOnError)
		key := fs.String("key", "custody.pem", "the private key file")
		_ = fs.Parse(os.Args[2:])
		priv, err := custody.LoadKey(*key)
		check(err)
		show(priv)
	default:
		usage()
	}
}

func show(priv ed25519.PrivateKey) {
	pub := priv.Public().(ed25519.PublicKey)
	fmt.Printf("key_id:     %s\npublic_key: %s\n", custody.KeyID(pub), custody.PublicKeyText(pub))
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "carnyx-custody:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: carnyx-custody keygen -out FILE | pubkey -key FILE")
	os.Exit(2)
}
