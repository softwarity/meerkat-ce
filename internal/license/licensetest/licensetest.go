// Package licensetest writes license files the way the issuer does, for the
// tests of other packages. Licenses are issued by Keygen, never by this
// gateway: the signing code used to ship in every binary for the tests' sake,
// and lives here now, imported by tests only.
//
// The format is written out again rather than shared with the parser, on
// purpose: license.Parse is the judge, and a file it refuses fails the tests
// that use it.
package licensetest

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/softwarity/meerkat/internal/license"
)

const (
	fileHeader    = "-----BEGIN LICENSE FILE-----"
	fileFooter    = "-----END LICENSE FILE-----"
	algorithm     = "base64+ed25519"
	signingPrefix = "license/"
)

type certificate struct {
	Enc string `json:"enc"`
	Sig string `json:"sig"`
	Alg string `json:"alg"`
}

type template struct {
	Edition   string `json:"edition"`
	Tenants   int    `json:"tenants,omitempty"`
	Instances int    `json:"instances,omitempty"`
	Expires   string `json:"expires,omitempty"`
}

type included struct {
	Type       string `json:"type"`
	Attributes struct {
		Metadata template `json:"metadata"`
	} `json:"attributes"`
}

type dataset struct {
	Data struct {
		ID         string `json:"id"`
		Attributes struct {
			Name   string     `json:"name"`
			Expiry *time.Time `json:"expiry"`
		} `json:"attributes"`
		Relationships struct {
			Product struct {
				Data struct {
					ID string `json:"id"`
				} `json:"data"`
			} `json:"product"`
		} `json:"relationships"`
	} `json:"data"`
	Included []included `json:"included"`
	Meta     struct {
		Issued time.Time `json:"issued"`
	} `json:"meta"`
}

// Sign writes lic as a license file of this product, signed with key. Only a
// key in the binary's production keys makes it count; tests pass their own.
func Sign(lic license.License, key ed25519.PrivateKey) ([]byte, error) {
	return SignFor(lic, key, license.ProductID)
}

// SignFor is Sign for another product's identifier: what a license for the
// wrong product looks like.
func SignFor(lic license.License, key ed25519.PrivateKey, product string) ([]byte, error) {
	var ds dataset
	ds.Data.ID = lic.ID
	ds.Data.Attributes.Name = lic.Licensee
	ds.Data.Attributes.Expiry = &lic.ExpiresAt
	ds.Data.Relationships.Product.Data.ID = product
	policy := included{Type: "policies"}
	policy.Attributes.Metadata = template{Edition: lic.Edition, Tenants: lic.Tenants, Instances: lic.Instances,
		Expires: lic.Expires}
	ds.Included = []included{policy}
	ds.Meta.Issued = lic.IssuedAt
	raw, err := json.Marshal(ds)
	if err != nil {
		return nil, fmt.Errorf("licensetest: %w", err)
	}
	enc := base64.StdEncoding.EncodeToString(raw)
	cert, err := json.Marshal(certificate{Enc: enc, Alg: algorithm,
		Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(signingPrefix+enc)))})
	if err != nil {
		return nil, fmt.Errorf("licensetest: %w", err)
	}
	return []byte(fileHeader + "\n" + base64.StdEncoding.EncodeToString(cert) + "\n" + fileFooter + "\n"), nil
}
