package admin

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/softwarity/meerkat/internal/jsonbody"
)

// What a request body may weigh. A body used to be read whole, whatever its
// size, on every endpoint - the internal plane's run report included, which
// a service reaches with no credential but the run identifier. One request
// was enough to make a node allocate as much as somebody cared to send.
//
// The default is generous for a form: a settings screen, a trust bundle, a
// directory's metadata, a role map over a large API all fit well under it.
// The endpoints that carry files say so with their own ceiling.
const (
	// maxBody is the default for a JSON body.
	maxBody = 1 << 20
	// maxReportBody: a service saying how far its run has got.
	maxReportBody = 64 << 10
	// maxBrandingBody: the logo, the favicon and two background images, as
	// data URIs (store.checkImageDataURI caps each, about 3.2 MB in all).
	maxBrandingBody = 8 << 20
	// maxVaultFileBody: an encrypted vault export, read back.
	maxVaultFileBody = 8 << 20
	// maxCatalogueBody: a whole language catalogue.
	maxCatalogueBody = 4 << 20
	// maxComposeBody: two configurations side by side, each up to the import
	// ceiling, a ZIP package in base64 weighing a third more than its bytes.
	maxComposeBody = 3 * maxConfigBytes
)

// errBodyTooLarge is what a body over its ceiling decodes to.
type errBodyTooLarge struct{ limit int64 }

func (e errBodyTooLarge) Error() string {
	return fmt.Sprintf("the request body is larger than the %s this endpoint accepts", sizeWords(e.limit))
}

// decodeStrict reads a JSON body of at most maxBody, refusing unknown fields.
func decodeStrict(r *http.Request, v any) error {
	return decodeUpTo(r, v, maxBody)
}

// decodeUpTo is decodeStrict with the endpoint's own ceiling.
func decodeUpTo(r *http.Request, v any, limit int64) error {
	return tooLarge(jsonbody.Decode(limitBody(r, limit), v), limit)
}

// limitBody bounds what is read from the request's body.
func limitBody(r *http.Request, limit int64) io.Reader {
	if r.Body == nil {
		return http.NoBody
	}
	return http.MaxBytesReader(nil, r.Body, limit)
}

// tooLarge turns the reader's refusal into a sentence that says the limit.
func tooLarge(err error, limit int64) error {
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return errBodyTooLarge{limit: limit}
	}
	return err
}

// bodyStatus is the answer to a body that could not be read: 413 when it was
// over its ceiling, 400 for anything else wrong with it.
func bodyStatus(err error) int {
	var big errBodyTooLarge
	if errors.As(err, &big) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}

func sizeWords(n int64) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
