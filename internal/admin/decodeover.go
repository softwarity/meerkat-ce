package admin

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/softwarity/meerkat/internal/jsonbody"
)

// decodeOver reads a JSON body of at most maxBody OVER dst, a pointer to a
// struct already holding what is stored: a field the body names replaces
// dst's, a struct the body names as an object is decoded over the same way,
// and a field it does not name keeps dst's value. A client that never heard of
// a field - an older console tab, a script, an agent - leaves it as it is,
// rather than switching it off by saving another one.
//
// Slices and maps are replaced whole, never merged: decoding straight over a
// stored value would let encoding/json keep an element's fields the body left
// out, and a map's keys it did not repeat. The body is decoded strictly into a
// fresh value first (unknown fields refused, errors located), and only the
// fields it names are carried over.
func decodeOver(r *http.Request, dst any) error {
	raw, err := io.ReadAll(limitBody(r, maxBody))
	if err != nil {
		return tooLarge(err, maxBody)
	}
	fresh := reflect.New(reflect.TypeOf(dst).Elem())
	if err := jsonbody.Decode(bytes.NewReader(raw), fresh.Interface()); err != nil {
		return err
	}
	var named any
	if err := json.Unmarshal(raw, &named); err != nil {
		return err
	}
	overlay(reflect.ValueOf(dst).Elem(), fresh.Elem(), named)
	return nil
}

// overlay copies into dst the parts of src the JSON value named says the body
// held: recursively into a struct named as an object, whole otherwise.
func overlay(dst, src reflect.Value, named any) {
	obj, isObject := named.(map[string]any)
	// A type that decodes itself decides what its object means: taken whole.
	if !isObject || dst.Kind() != reflect.Struct || reflect.PointerTo(dst.Type()).Implements(unmarshalerType) {
		dst.Set(src)
		return
	}
	t := dst.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if tag == "-" {
			continue
		}
		// An embedded struct without a name of its own is flattened by
		// encoding/json: its fields sit in the same object.
		if f.Anonymous && tag == "" && f.Type.Kind() == reflect.Struct {
			overlay(dst.Field(i), src.Field(i), obj)
			continue
		}
		name := tag
		if name == "" {
			name = f.Name
		}
		if v, ok := lookupKey(obj, name); ok {
			overlay(dst.Field(i), src.Field(i), v)
		}
	}
}

var unmarshalerType = reflect.TypeFor[json.Unmarshaler]()

// lookupKey finds a field's key the way encoding/json does: exactly, else
// regardless of case.
func lookupKey(obj map[string]any, name string) (any, bool) {
	if v, ok := obj[name]; ok {
		return v, true
	}
	for k, v := range obj {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return nil, false
}
