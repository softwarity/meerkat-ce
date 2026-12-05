package config

import "testing"

// A file exported before 1.32 carried the page's own field list: it still
// imports, the list read into the Identity section of a route that declared
// nothing, and dropped from one whose Identity already speaks.
func TestAnOlderPageFieldListStillImports(t *testing.T) {
	d, err := Unmarshal([]byte(`version: 1
routes:
  - id: page
    name: page
    isUi: true
    ui:
      userInfo: {enabled: true, fields: {username: username, email: mail}}
  - id: both
    name: both
    isUi: true
    identity: {mechanism: headers, attributes: [{field: userid}]}
    ui:
      userInfo: {enabled: true, fields: {username: ""}}
`))
	if err != nil {
		t.Fatalf("an older file is refused: %v", err)
	}
	page, both := d.Routes[0], d.Routes[1]
	if page.Identity == nil || len(page.Identity.Attributes) != 2 ||
		page.Identity.Attributes[1].Field != "email" || page.Identity.Attributes[1].As != "mail" {
		t.Fatalf("page: %+v", page.Identity)
	}
	if len(both.Identity.Attributes) != 1 || both.Identity.Attributes[0].Field != "userid" {
		t.Fatalf("both: %+v", both.Identity)
	}
}

// The role mapping travels on a route that has no spec - a page that names
// its application's roles - and comes back as it went.
func TestARoleMappingWithoutASpecTravels(t *testing.T) {
	d, err := Unmarshal([]byte(`version: 1
routes:
  - id: ui
    name: ui
    isUi: true
    api: {roleMap: {ROLE_ADMIN: flight-doc-admin}}
`))
	if err != nil {
		t.Fatal(err)
	}
	r := d.Routes[0]
	trimRoute(&r)
	if r.API == nil || r.API.RoleMap["ROLE_ADMIN"] != "flight-doc-admin" {
		t.Fatalf("the mapping was lost: %+v", r.API)
	}
}
