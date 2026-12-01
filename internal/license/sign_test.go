package license

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

// Sign writes a license the way the issuer does, so that the tests exercise
// the real format. Licenses are issued by Keygen, never by this gateway: the
// tests of other packages have the same in licensetest, which this package's
// own tests cannot import (it imports this one).
func Sign(lic License, key ed25519.PrivateKey) ([]byte, error) {
	return signFor(lic, key, ProductID)
}

func signFor(lic License, key ed25519.PrivateKey, product string) ([]byte, error) {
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
		return nil, fmt.Errorf("license: %w", err)
	}
	enc := base64.StdEncoding.EncodeToString(raw)
	cert, err := json.Marshal(certificate{Enc: enc, Alg: algorithm,
		Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(signingPrefix+enc)))})
	if err != nil {
		return nil, fmt.Errorf("license: %w", err)
	}
	return []byte(fileHeader + "\n" + base64.StdEncoding.EncodeToString(cert) + "\n" + fileFooter + "\n"), nil
}
