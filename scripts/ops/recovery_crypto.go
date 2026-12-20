// Offline cryptographic work for the controlled V1 recovery command.
// All inputs (including the wrapping key) arrive over stdin. The verifier
// never returns decrypted Vault values.
package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
)

var invalid = errors.New("recovery cryptographic check failed")

func gcm(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, invalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Vault's NewGCMWithRandomNonce format likewise prefixes the 12-byte nonce.
func open(key, data, aad []byte) ([]byte, error) {
	a, err := gcm(key)
	if err != nil || len(data) < a.NonceSize()+a.Overhead() {
		return nil, invalid
	}
	return a.Open(nil, data[:a.NonceSize()], data[a.NonceSize():], aad)
}

func seal(key, data, aad []byte) ([]byte, error) {
	a, err := gcm(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, data, aad), nil
}

type vaultConfig struct {
	MAC      []byte
	Keys     map[string][]byte
	External map[string]map[string]string
}

type vaultRecord struct {
	Organization, ID, Provider, Version string
	Ciphertext                          []byte
	Reference                           *string
}

type vaultInput struct {
	Config   vaultConfig
	Master   string
	Records  []vaultRecord
	External map[string]map[string][]byte
}

type envelope struct {
	Master        string
	Wrapped, Data []byte
}

type reference struct {
	Ref string
	MAC []byte
}

func verifyVault(in vaultInput) error {
	cfg := in.Config
	version := regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	if len(cfg.MAC) != 32 || len(cfg.Keys["v1"]) != 32 {
		return invalid
	}
	seen := map[string]bool{string(cfg.MAC): true}
	for name, key := range cfg.Keys {
		if !version.MatchString(name) || len(key) != 32 || seen[string(key)] {
			return invalid
		}
		seen[string(key)] = true
	}
	if in.Master != "" && len(cfg.Keys[in.Master]) != 32 || in.Master == "" && len(in.Records) != 0 {
		return invalid
	}
	for _, record := range in.Records {
		aad := record.Organization + "/" + record.ID + "/" + record.Provider + "/" + record.Version
		switch record.Provider {
		case "builtin":
			var enc envelope
			if record.Reference != nil || json.Unmarshal(record.Ciphertext, &enc) != nil {
				return invalid
			}
			dek, err := open(cfg.Keys[enc.Master], enc.Wrapped, []byte(aad))
			if err != nil {
				return invalid
			}
			value, err := open(dek, enc.Data, []byte(aad))
			clear(dek)
			if err != nil || len(value) == 0 {
				return invalid
			}
			clear(value)
		case "external":
			var ref reference
			if len(record.Ciphertext) != 0 || record.Reference == nil ||
				json.Unmarshal([]byte(*record.Reference), &ref) != nil ||
				cfg.External[record.Organization][ref.Ref] == "" {
				return invalid
			}
			value := in.External[record.Organization][ref.Ref]
			if len(bytes.TrimSpace(value)) == 0 || len(value) > 1<<20 {
				return invalid
			}
			// Match secrets.Config.mac and resolve, including the JSON newline.
			mac := hmac.New(sha256.New, cfg.MAC)
			if json.NewEncoder(mac).Encode([]string{"external", aad, ref.Ref, base64.StdEncoding.EncodeToString(value)}) != nil ||
				!hmac.Equal(mac.Sum(nil), ref.MAC) {
				return invalid
			}
		default:
			return invalid
		}
	}
	return nil
}

func run() error {
	if len(os.Args) != 2 {
		return invalid
	}
	if os.Args[1] == "verify-vault" {
		var in vaultInput
		if json.NewDecoder(os.Stdin).Decode(&in) != nil {
			return invalid
		}
		return verifyVault(in)
	}
	var input struct {
		Key, Data, AAD []byte
	}
	if json.NewDecoder(os.Stdin).Decode(&input) != nil {
		return invalid
	}
	var result []byte
	var err error
	switch os.Args[1] {
	case "seal":
		result, err = seal(input.Key, input.Data, input.AAD)
	case "open":
		result, err = open(input.Key, input.Data, input.AAD)
	default:
		return invalid
	}
	if err != nil {
		return invalid
	}
	defer clear(result)
	_, err = os.Stdout.Write(result)
	return err
}

func main() {
	if run() != nil {
		fmt.Fprintln(os.Stderr, "recovery cryptographic check failed")
		os.Exit(1)
	}
}
