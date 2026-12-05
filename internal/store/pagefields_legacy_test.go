package store

import (
	"reflect"
	"testing"
)

// The page field list written before 1.32 becomes the Identity section of a
// route that declared nothing, names kept; a route whose Identity already
// speaks keeps it untouched.
func TestThePageFieldListBefore132StillReads(t *testing.T) {
	fields := map[string]string{"email": "email", "username": "", "territory": "data-territory"}

	var r Route
	LiftPageFields(&r, fields)
	want := []IdentityAttr{{Field: "username"}, {Field: "email"}, {Field: "territory", As: "data-territory"}}
	if r.Identity == nil || r.Identity.Mechanism != "" || !reflect.DeepEqual(r.Identity.Attributes, want) {
		t.Fatalf("lifted: %+v", r.Identity)
	}

	forwards := Route{Identity: &IdentityForward{Mechanism: "headers", Attributes: []IdentityAttr{{Field: "userid"}}}}
	LiftPageFields(&forwards, fields)
	if len(forwards.Identity.Attributes) != 1 {
		t.Fatalf("an Identity that speaks was rewritten: %+v", forwards.Identity)
	}

	// A transport with nothing ticked forwards nothing; lifting would start
	// sending the page's fields to the server, so it does not.
	empty := Route{Identity: &IdentityForward{Mechanism: "headers"}}
	LiftPageFields(&empty, fields)
	if len(empty.Identity.Attributes) != 0 {
		t.Fatalf("a forwarding route was given attributes: %+v", empty.Identity)
	}
}

// Read from the database: the ui column as a 1.31 gateway wrote it.
func TestARouteStoredWithPageFieldsReadsThemFromIdentity(t *testing.T) {
	var r Route
	err := decodeRouteOptions(&r, routeColumns{ui: `{"userInfo":{"enabled":true,"fields":{"username":"user"}}}`})
	if err != nil {
		t.Fatal(err)
	}
	if r.UI == nil || r.UI.UserInfo == nil || !r.UI.UserInfo.Enabled {
		t.Fatalf("ui: %+v", r.UI)
	}
	if r.Identity == nil || !reflect.DeepEqual(r.Identity.Attributes, []IdentityAttr{{Field: "username", As: "user"}}) {
		t.Fatalf("identity: %+v", r.Identity)
	}
}
