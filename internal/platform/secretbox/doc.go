// Package secretbox encrypts small secrets (supplier payment credentials) at
// rest with AES-256-GCM.
//
// Keys live outside the database, in a key ring identified by key id. Every
// ciphertext is written under the active key and tagged with that id, so keys
// can be rotated by adding a new one, re-encrypting rows, then retiring the old.
// Each encryption authenticates caller-supplied associated data (AAD) built from
// the row it belongs to, so a ciphertext copied to another row or column fails
// to open.
//
// The package imports nothing from this repository.
package secretbox
