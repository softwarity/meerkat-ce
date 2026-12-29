package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/store"
)

// oidcRoute is a route bound to a client with the oidc mechanism. Its claims
// are written the former way, as a list of their own: the API still reads
// it, into the Identity section.
func oidcRoute(name, client string, order int) string {
	return fmt.Sprintf(`{
  "name": %q, "order": %d, "enabled": true, "upstream": "http://app.invalid",
  "predicates": [{"type": "path", "args": {"patterns": ["/app/**"]}}],
  "identity": {"mechanism": "oidc", "client": %q,
    "attributes": [{"field": "username"}],
    "claims": [{"name": "preferred_username", "field": "username"}, {"name": "tier", "value": "gold"}]}
}`, name, order, client)
}

// The whole life of a client on the Enterprise image: declared with its
// secret shown once, listed with its routes and never its hash, edited without
// losing its secret, given a new secret, and refused deletion while a route
// signs people into it - the refusal naming the route.
func TestOIDCClientsLifeCycle(t *testing.T) {
	f := setupEE(t)
	code, out := f.call(t, "POST", "/api/oidc/clients",
		`{"id": "billing", "tokenTtl": "PT10M"}`, f.rootC)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, out)
	}
	var created oidcClientIssued
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatal(err)
	}
	if !created.Client.Confidential || !strings.HasPrefix(created.Secret, store.OIDCSecretPrefix) ||
		!strings.HasPrefix(created.Secret, created.Client.SecretPrefix) {
		t.Fatalf("a new client is confidential and comes with its secret: %s", out)
	}
	if strings.Contains(out, store.HashOIDCSecret(created.Secret)) {
		t.Fatal("the secret's hash left the server")
	}
	if code, out := f.call(t, "POST", "/api/oidc/clients", `{"id": "billing"}`, f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, "already called") {
		t.Fatalf("a duplicate id: %d %s", code, out)
	}
	if code, out := f.call(t, "POST", "/api/oidc/clients", `{"id": "spa", "confidential": false, "redirectUris": []}`, f.rootC); code != http.StatusCreated || strings.Contains(out, `"secret"`) {
		t.Fatalf("a public client comes without a secret: %d %s", code, out)
	}
	if code, out := f.call(t, "POST", "/api/oidc/clients", `{"id": "x"}`, f.plainC); code != http.StatusForbidden {
		t.Fatalf("a plain account: %d %s", code, out)
	}

	// A route binds to it; one naming a client nobody declared is refused,
	// with the clients there are.
	if code, out := f.call(t, "PUT", "/api/routes/admins", oidcRoute("billing-admins", "billing", 1), f.rootC); code != http.StatusOK {
		t.Fatalf("route bound to billing: %d %s", code, out)
	}
	// The route named its client, as routes did: the client took its
	// upstream, and is from then on the application behind it.
	if c, err := f.api.st.GetOIDCClient(context.Background(), "billing"); err != nil || c.Upstream != "http://app.invalid" {
		t.Fatalf("the client did not take the upstream of the route that named it: %+v %v", c, err)
	}
	// A route does not choose its client: on that upstream it is billing's,
	// whatever it names; on an upstream with no client, the oidc mechanism
	// is refused, saying what to declare.
	if code, out := f.call(t, "PUT", "/api/routes/same", oidcRoute("same", "nobody", 2), f.rootC); code != http.StatusOK ||
		!strings.Contains(out, `"client":"billing"`) {
		t.Fatalf("a route on the client's upstream: %d %s", code, out)
	}
	if code, out := f.call(t, "DELETE", "/api/routes/same", "", f.rootC); code >= 300 {
		t.Fatalf("delete the route: %d %s", code, out)
	}
	elsewhere := strings.Replace(oidcRoute("ghost", "billing", 2), "http://app.invalid", "http://elsewhere.invalid", 1)
	if code, out := f.call(t, "PUT", "/api/routes/ghost", elsewhere, f.rootC); code != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "needs an OIDC client on this route's upstream") {
		t.Fatalf("an oidc route on an upstream with no client: %d %s", code, out)
	}
	// A client is not named by hand: it is called by the host of its
	// upstream. An upstream that names nothing leaves the id to pass.
	if code, out := f.call(t, "POST", "/api/oidc/clients", `{"upstream": "http://Reports.apps.svc:8080/", "confidential": false}`, f.rootC); code != http.StatusCreated ||
		!strings.Contains(out, `"id":"reports.apps.svc"`) || !strings.Contains(out, `"upstream":"http://reports.apps.svc:8080"`) {
		t.Fatalf("a client named after its upstream: %d %s", code, out)
	}
	if code, out := f.call(t, "DELETE", "/api/oidc/clients/reports.apps.svc", "", f.rootC); code >= 300 {
		t.Fatalf("delete it: %d %s", code, out)
	}
	if code, out := f.call(t, "POST", "/api/oidc/clients", `{"upstream": "http://10.0.0.7:8080"}`, f.rootC); code != http.StatusUnprocessableEntity ||
		!strings.Contains(out, "gives the client no name") {
		t.Fatalf("an upstream that names nothing: %d %s", code, out)
	}
	// One client an upstream.
	if code, out := f.call(t, "POST", "/api/oidc/clients", `{"id": "second", "upstream": "http://app.invalid/"}`, f.rootC); code != http.StatusUnprocessableEntity ||
		!strings.Contains(out, `already has the OIDC client \"billing\"`) {
		t.Fatalf("a second client on an upstream: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/routes/reserved", strings.Replace(oidcRoute("reserved", "billing", 3), `"tier"`, `"iss"`, 1), f.rootC); code != http.StatusUnprocessableEntity ||
		!strings.Contains(out, `identity claim \"iss\" for a fixed value is not allowed`) {
		t.Fatalf("a reserved claim: %d %s", code, out)
	}

	code, out = f.call(t, "GET", "/api/oidc/clients", "", f.rootC)
	var list []oidcClientView
	if err := json.Unmarshal([]byte(out), &list); err != nil || code != http.StatusOK || len(list) != 2 {
		t.Fatalf("list: %d %s", code, out)
	}
	if list[0].ID != "billing" || len(list[0].Routes) != 1 || list[0].Routes[0].Name != "billing-admins" ||
		list[1].Routes == nil || len(list[1].Routes) != 0 {
		t.Fatalf("the routes bound to each client: %s", out)
	}

	// An edit sent back whole, as the console reads it, keeps the secret.
	edit := strings.Replace(out[1:strings.Index(out, `},{"id":"spa"`)+1], `"audience":""`, `"audience":"billing-api"`, 1)
	if code, out := f.call(t, "PUT", "/api/oidc/clients/billing", edit, f.rootC); code != http.StatusOK || !strings.Contains(out, `"audience":"billing-api"`) ||
		!strings.Contains(out, `"secretPrefix":"`+created.Client.SecretPrefix+`"`) {
		t.Fatalf("edit: %d %s\nsent %s", code, out, edit)
	}
	if code, out := f.call(t, "PUT", "/api/oidc/clients/billing", `{"id": "other"}`, f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, "cannot change") {
		t.Fatalf("an id changed: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/oidc/clients/nobody", `{"audience": "x"}`, f.rootC); code != http.StatusNotFound {
		t.Fatalf("edit of an unknown client: %d %s", code, out)
	}
	// A client declares no return address: one passed is refused, saying
	// where the addresses come from, on a write as on a creation.
	for _, w := range []struct{ method, path, body string }{
		{"PUT", "/api/oidc/clients/billing", `{"redirectUris": ["https://x.example.com/cb"]}`},
		{"POST", "/api/oidc/clients", `{"id": "elsewhere", "redirectUris": ["https://x.example.com/cb"]}`},
	} {
		if code, out := f.call(t, w.method, w.path, w.body, f.rootC); code != http.StatusUnprocessableEntity ||
			!strings.Contains(out, "a client declares no return address") || !strings.Contains(out, "bind the application's route") {
			t.Fatalf("%s %s with a redirect uri: %d %s", w.method, w.path, code, out)
		}
	}

	// A new secret: the old one stops working.
	code, out = f.call(t, "POST", "/api/oidc/clients/billing/secret", "", f.rootC)
	var renewed oidcClientIssued
	if err := json.Unmarshal([]byte(out), &renewed); err != nil || code != http.StatusOK || renewed.Secret == "" || renewed.Secret == created.Secret {
		t.Fatalf("new secret: %d %s", code, out)
	}
	c, err := f.api.st.GetOIDCClient(context.Background(), "billing")
	if err != nil || c.SecretMatches(created.Secret) || !c.SecretMatches(renewed.Secret) {
		t.Fatalf("the old secret still works, or the new one does not: %v", err)
	}
	if code, out := f.call(t, "POST", "/api/oidc/clients/spa/secret", "", f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, "public") {
		t.Fatalf("a secret for a public client: %d %s", code, out)
	}

	// Deletion is refused while a route signs people into it.
	if code, out := f.call(t, "DELETE", "/api/oidc/clients/billing", "", f.rootC); code != http.StatusConflict || !strings.Contains(out, "billing-admins") {
		t.Fatalf("delete while used: %d %s", code, out)
	}
	if code, out := f.call(t, "DELETE", "/api/routes/admins", "", f.rootC); code != http.StatusNoContent {
		t.Fatalf("route delete: %d %s", code, out)
	}
	if code, out := f.call(t, "DELETE", "/api/oidc/clients/billing", "", f.rootC); code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", code, out)
	}
	if code, _ := f.call(t, "DELETE", "/api/oidc/clients/billing", "", f.rootC); code != http.StatusNotFound {
		t.Fatalf("a second delete: %d", code)
	}

	// Every write is in the trail, and no secret is.
	events, err := f.api.st.ListAuditEvents(context.Background(), store.AuditFilter{Target: "oidc-client"})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, e := range events {
		actions[e.Action] = true
		raw, _ := json.Marshal(e)
		if strings.Contains(string(raw), created.Secret) || strings.Contains(string(raw), renewed.Secret) {
			t.Errorf("a secret reached the trail: %s", raw)
		}
	}
	for _, a := range []string{"oidc.client.create", "oidc.client.update", "oidc.client.secret", "oidc.client.delete"} {
		if !actions[a] {
			t.Errorf("no %s in the trail: %v", a, actions)
		}
	}
}

// A client declares no address, and the list says where the provider accepts
// one: under each enabled route's path, on the
// gateway's public address or the route's own host - and which route covers
// a whole host.
func TestAnOIDCClientShowsWhereItIsAccepted(t *testing.T) {
	f := setupEE(t)
	declareAppNames(t, f, "gw.example.com")
	code, out := f.call(t, "POST", "/api/oidc/clients", `{"id": "rabbitmq", "confidential": false}`, f.rootC)
	if code != http.StatusCreated || !strings.Contains(out, `"acceptedUnder":[]`) {
		t.Fatalf("a client: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/routes/rmq", strings.Replace(oidcRoute("rmq", "rabbitmq", 1), "/app/**", "/rabbitmq/**", 1), f.rootC); code != http.StatusOK {
		t.Fatalf("route: %d %s", code, out)
	}
	whole := strings.Replace(oidcRoute("rmq-host", "rabbitmq", 2), `[{"type": "path", "args": {"patterns": ["/app/**"]}}]`,
		`[{"type": "host", "args": {"hosts": ["rmq.example.com"]}}]`, 1)
	if code, out := f.call(t, "PUT", "/api/routes/rmq-host", whole, f.rootC); code != http.StatusOK {
		t.Fatalf("whole-host route: %d %s", code, out)
	}
	off := strings.Replace(strings.Replace(oidcRoute("rmq-off", "rabbitmq", 3), "/app/**", "/off/**", 1), `"enabled": true`, `"enabled": false`, 1)
	if code, out := f.call(t, "PUT", "/api/routes/rmq-off", off, f.rootC); code != http.StatusOK {
		t.Fatalf("disabled route: %d %s", code, out)
	}
	code, out = f.call(t, "GET", "/api/oidc/clients", "", f.rootC)
	var list []oidcClientView
	if err := json.Unmarshal([]byte(out), &list); err != nil || code != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: %d %s", code, out)
	}
	got := list[0]
	if strings.Join(got.AcceptedUnder, " ") != "https://gw.example.com/rabbitmq/ https://rmq.example.com/" {
		t.Fatalf("accepted under: %q", got.AcceptedUnder)
	}
	if len(got.WholeHostRoutes) != 1 || got.WholeHostRoutes[0] != "rmq-host" {
		t.Fatalf("whole host routes: %q", got.WholeHostRoutes)
	}
	// What was read goes back as it is: the derived fields are ignored.
	if code, out := f.call(t, "PUT", "/api/oidc/clients/rabbitmq", out[1:len(out)-2], f.rootC); code != http.StatusOK {
		t.Fatalf("the view sent back: %d %s", code, out)
	}
}

// The community image reads, deletes, and refuses the rest with the edition's
// sentence - and a route cannot be switched to oidc there either.
func TestOIDCClientsAreEnterprise(t *testing.T) {
	if edition.Enterprise {
		t.Skip("Enterprise build: the community image's refusal is asserted on the community build")
	}
	f := setupBare(t)
	want := "The OIDC provider is part of the Enterprise edition"
	if code, out := f.call(t, "POST", "/api/oidc/clients", `{"id": "billing"}`, f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, want) {
		t.Fatalf("create on the community image: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/routes/r", oidcRoute("r", "billing", 1), f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, want) {
		t.Fatalf("an oidc route on the community image: %d %s", code, out)
	}
	if code, out := f.call(t, "GET", "/api/oidc/clients", "", f.rootC); code != http.StatusOK || strings.TrimSpace(out) != "[]" {
		t.Fatalf("the list is readable, and a list: %d %s", code, out)
	}
	// What a database brought over can be removed.
	if _, err := f.api.st.CreateOIDCClient(context.Background(), store.OIDCClient{ID: "old"}); err != nil {
		t.Fatal(err)
	}
	if code, out := f.call(t, "PUT", "/api/oidc/clients/old", `{"audience": "o"}`, f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, want) {
		t.Fatalf("edit on the community image: %d %s", code, out)
	}
	if code, out := f.call(t, "POST", "/api/oidc/clients/old/secret", "", f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, want) {
		t.Fatalf("secret on the community image: %d %s", code, out)
	}
	if code, out := f.call(t, "DELETE", "/api/oidc/clients/old", "", f.rootC); code != http.StatusNoContent {
		t.Fatalf("delete on the community image: %d %s", code, out)
	}
}

// The agent's tools do what the console does, through the same code.
func TestOIDCClientTools(t *testing.T) {
	f := setupEE(t)
	ctx := context.WithValue(context.Background(), mcpActorKey{}, store.User{ID: "root", Username: "root", Root: true})
	out, err := f.api.toolSaveOIDCClient(ctx, json.RawMessage(`{"id": "billing", "tokenTtl": "PT10M"}`))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(map[string]any)
	if res["created"] != true || !strings.HasPrefix(fmt.Sprint(res["secret"]), store.OIDCSecretPrefix) {
		t.Fatalf("a new confidential client comes with its secret: %v", res)
	}
	// What is passed is what changes: the token lifetime stays.
	out, err = f.api.toolSaveOIDCClient(ctx, json.RawMessage(`{"id": "billing", "audience": "billing-api"}`))
	if err != nil {
		t.Fatal(err)
	}
	view := out.(map[string]any)["client"].(oidcClientView)
	if view.Audience != "billing-api" || view.TokenTTL != "PT10M" || out.(map[string]any)["secret"] != nil {
		t.Fatalf("a partial edit: %+v", out)
	}
	if _, err := f.api.toolSaveOIDCClient(ctx, json.RawMessage(`{"id": "billing", "colour": "red"}`)); err == nil {
		t.Fatal("an invented field was accepted")
	}
	out, err = f.api.toolRegenerateOIDCSecret(ctx, json.RawMessage(`{"id": "billing"}`))
	if err != nil || out.(map[string]any)["secret"] == "" {
		t.Fatalf("regenerate: %v %v", out, err)
	}
	if _, err := f.api.toolRegenerateOIDCSecret(ctx, json.RawMessage(`{"id": "nobody"}`)); err == nil || !strings.Contains(err.Error(), "list_oidc_clients") {
		t.Fatalf("an unknown client: %v", err)
	}
	out, err = f.api.toolListOIDCClients(ctx, nil)
	if err != nil || len(out.(map[string]any)["clients"].([]oidcClientView)) != 1 {
		t.Fatalf("list: %v %v", out, err)
	}
	if _, err := f.api.toolDeleteOIDCClient(ctx, json.RawMessage(`{"id": "billing"}`)); err != nil {
		t.Fatal(err)
	}
}

// An application that imposes its secret (its chart generates it, its vendor
// fixed it) brings it: kept as a hash like a drawn one, never sent back, and
// held to a length a leaked export does not give away.
func TestAnOIDCClientKeepsTheApplicationsSecret(t *testing.T) {
	f := setupEE(t)
	const given = "chart-generated-0123456789"
	code, out := f.call(t, "POST", "/api/oidc/clients", `{"id": "dbui", "secret": "`+given+`"}`, f.rootC)
	if code != http.StatusCreated || strings.Contains(out, given) || strings.Contains(out, `"secret":"`) ||
		!strings.Contains(out, `"secretPrefix":"`+store.OIDCFingerprint(store.HashOIDCSecret(given))+`"`) || strings.Contains(out, `"secretPrefix":"char`) {
		t.Fatalf("a client created with the application's secret: %d %s", code, out)
	}
	c, err := f.api.st.GetOIDCClient(context.Background(), "dbui")
	if err != nil || !c.SecretMatches(given) {
		t.Fatalf("the application's secret does not sign in: %v", err)
	}

	for _, w := range []struct{ method, path, body, says string }{
		{"POST", "/api/oidc/clients", `{"id": "short", "secret": "too-short"}`, "from 16 to 256"},
		{"POST", "/api/oidc/clients", `{"id": "spaced", "secret": "a secret with spaces"}`, "a space"},
		{"POST", "/api/oidc/clients", `{"id": "spa", "confidential": false, "secret": "` + given + `"}`, "is public"},
		{"PUT", "/api/oidc/clients/dbui", `{"secret": "` + given + `"}`, "/secret"},
		{"POST", "/api/oidc/clients/dbui/secret", `{"secret": "short"}`, "from 16 to 256"},
	} {
		if code, out := f.call(t, w.method, w.path, w.body, f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, w.says) {
			t.Fatalf("%s %s %s: %d %s", w.method, w.path, w.body, code, out)
		}
	}
	if code, out := f.call(t, "POST", "/api/oidc/clients/dbui/secret", `{"colour": "red"}`, f.rootC); code != http.StatusBadRequest {
		t.Fatalf("an invented field: %d %s", code, out)
	}

	// The application's secret changed: the old one stops at once.
	const next = "chart-rotated-abcdefghijklm"
	code, out = f.call(t, "POST", "/api/oidc/clients/dbui/secret", `{"secret": "`+next+`"}`, f.rootC)
	if code != http.StatusOK || strings.Contains(out, next) || strings.Contains(out, `"secret":"`) {
		t.Fatalf("the application's new secret: %d %s", code, out)
	}
	c, err = f.api.st.GetOIDCClient(context.Background(), "dbui")
	if err != nil || c.SecretMatches(given) || !c.SecretMatches(next) {
		t.Fatalf("the old secret still works, or the new one does not: %v", err)
	}
	// And drawing one is still what an empty body does.
	if code, out := f.call(t, "POST", "/api/oidc/clients/dbui/secret", "", f.rootC); code != http.StatusOK || !strings.Contains(out, `"secret":"`+store.OIDCSecretPrefix) {
		t.Fatalf("a drawn secret after a given one: %d %s", code, out)
	}

	events, err := f.api.st.ListAuditEvents(context.Background(), store.AuditFilter{Target: "oidc-client"})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		raw, _ := json.Marshal(e)
		// Not the secret, and not its start either: the trail is read by more
		// people than the client's screen.
		if strings.Contains(string(raw), given[:4]) || strings.Contains(string(raw), next[:4]) || strings.Contains(string(raw), store.OIDCSecretPrefix) {
			t.Errorf("a secret reached the trail: %s", raw)
		}
	}

	// The agent passes it the same way.
	ctx := context.WithValue(context.Background(), mcpActorKey{}, store.User{ID: "root", Username: "root", Root: true})
	res, err := f.api.toolSaveOIDCClient(ctx, json.RawMessage(`{"id": "agent-made", "secret": "`+given+`"}`))
	if err != nil || res.(map[string]any)["secret"] != nil {
		t.Fatalf("an agent's client with the application's secret: %v %v", res, err)
	}
	res, err = f.api.toolRegenerateOIDCSecret(ctx, json.RawMessage(`{"id": "agent-made", "secret": "`+next+`"}`))
	if err != nil || res.(map[string]any)["secret"] != nil {
		t.Fatalf("an agent setting the application's secret: %v %v", res, err)
	}
	if c, err := f.api.st.GetOIDCClient(context.Background(), "agent-made"); err != nil || !c.SecretMatches(next) {
		t.Fatalf("the agent's secret does not sign in: %v", err)
	}
}

// The console draws a secret in the browser, in the shape the server draws
// it, and hands it over: the list shows it as a drawn one.
func TestASecretDrawnByTheConsoleKeepsTheDrawnPrefix(t *testing.T) {
	f := setupEE(t)
	drawn, _, _, err := store.NewOIDCSecret()
	if err != nil {
		t.Fatal(err)
	}
	code, out := f.call(t, "POST", "/api/oidc/clients", `{"id": "drawn", "secret": "`+drawn+`"}`, f.rootC)
	if code != http.StatusCreated || strings.Contains(out, drawn) || !strings.Contains(out, `"secretPrefix":"`+drawn[:12]+`"`) {
		t.Fatalf("a console-drawn secret: %d %s", code, out)
	}
}

// A trial names what it is missing before it asks the provider anything.
func TestATrialSaysWhoItCannotTry(t *testing.T) {
	f := setupEE(t)
	if code, out := f.call(t, "POST", "/api/oidc/clients", `{"id": "app"}`, f.rootC); code != http.StatusCreated {
		t.Fatalf("client: %d %s", code, out)
	}
	for _, c := range []struct{ path, body, says string }{
		{"/api/oidc/clients/app/try", `{}`, "whom to try it for"},
		{"/api/oidc/clients/app/try", `{"user": "nobody"}`, `no account \"nobody\"`},
		{"/api/oidc/clients/app/try", `{"user": "bob", "tenant": "nowhere"}`, `no tenant \"nowhere\"`},
	} {
		if code, out := f.call(t, "POST", c.path, c.body, f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, c.says) {
			t.Fatalf("%s: %d %s", c.body, code, out)
		}
	}
	if code, _ := f.call(t, "POST", "/api/oidc/clients/ghost/try", `{"user": "bob"}`, f.rootC); code != http.StatusNotFound {
		t.Fatalf("an unknown client: %d", code)
	}
	if code, _ := f.call(t, "POST", "/api/oidc/clients/app/try", `{"user": "bob"}`, f.plainC); code != http.StatusForbidden {
		t.Fatalf("a plain account: %d", code)
	}
}

// TestASecretToReadIsRefusedUntilItCanBeRead: a Secret key that cannot be
// read is refused when it is chosen - here, off Kubernetes - rather than at the
// application's first sign-in; so is a malformed one, and one given beside a
// secret. Off Kubernetes, the list of Secrets is empty.
func TestASecretToReadIsRefusedUntilItCanBeRead(t *testing.T) {
	f := setupEE(t)
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	for _, w := range []struct{ method, path, body, says string }{
		{"POST", "/api/oidc/clients", `{"id": "wiki", "secretRef": "apps/wiki-oidc/client-secret"}`, "does not run in Kubernetes"},
		{"POST", "/api/oidc/clients", `{"id": "wiki", "secretRef": "wiki-oidc/client-secret"}`, "namespace/name/key"},
		{"POST", "/api/oidc/clients", `{"id": "wiki", "secretRef": "apps/w/k", "secret": "chart-generated-0123456789"}`, "one of the two"},
		{"POST", "/api/oidc/clients", `{"id": "wiki", "confidential": false, "secretRef": "apps/w/k"}`, "is public"},
	} {
		if code, out := f.call(t, w.method, w.path, w.body, f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, w.says) {
			t.Fatalf("%s %s %s: %d %s", w.method, w.path, w.body, code, out)
		}
	}
	if code, _ := f.call(t, "POST", "/api/oidc/clients", `{"id": "wiki"}`, f.rootC); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	if code, out := f.call(t, "POST", "/api/oidc/clients/wiki/secret", `{"secretRef": "apps/wiki-oidc/client-secret"}`, f.rootC); code != http.StatusUnprocessableEntity || !strings.Contains(out, "does not run in Kubernetes") {
		t.Fatalf("set: %d %s", code, out)
	}
	if code, out := f.call(t, "GET", "/api/oidc/secrets", "", f.rootC); code != http.StatusOK || strings.TrimSpace(out) != "[]" {
		t.Fatalf("sources: %d %s", code, out)
	}
}

// A route ticked on a new client takes the oidc mechanism and nothing else
// of it moves: the facts it declares, the names they travel under, the shape
// of its roles, its fixed values and its issuer. What only a route's own JWT
// reads (lifetime, audience, algorithm) is let go, as its editor lets it go.
// A route that declared nothing sends every fact, which is what its Identity
// section shows ticked: binding it must not untick any.
func TestARouteBoundFromItsClientKeepsWhatItDeclares(t *testing.T) {
	f := setupEE(t)
	ctx := context.Background()
	// The installation's own facts first: defined later, they would be
	// ticked on the routes that already declare something.
	if code, out := f.call(t, "PUT", "/api/model/user-fields", `{"fields":[{"name":"badge","kind":"text"}]}`, f.rootC); code != http.StatusOK {
		t.Fatalf("user field: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/model/tenant-fields", `{"fields":[{"name":"region","kind":"text"}]}`, f.rootC); code != http.StatusOK {
		t.Fatalf("tenant field: %d %s", code, out)
	}
	route := func(id, path, upstream, identity string) {
		t.Helper()
		body := fmt.Sprintf(`{"name": %q, "order": 1, "enabled": true, "upstream": %q,
  "predicates": [{"type": "path", "args": {"patterns": [%q]}}]%s}`, id, upstream, path, identity)
		if code, out := f.call(t, "PUT", "/api/routes/"+id, body, f.rootC); code != http.StatusOK {
			t.Fatalf("route %s: %d %s", id, code, out)
		}
	}
	route("chosen", "/chosen/**", "http://app.invalid", `, "identity": {"mechanism": "signed-jwt",
    "attributes": [{"field": "username", "as": "login"}, {"field": "roles", "expr": "{{.Roles | join \" \"}}"}, {"field": "badge"}],
    "fixed": [{"name": "tier", "value": "gold"}],
    "ttl": "PT5M", "audience": "orders", "algorithm": "EdDSA", "issuer": "https://issuer.example.com"}`)
	route("bare", "/bare/**", "http://app.invalid", "")
	route("elsewhere", "/elsewhere/**", "http://other.invalid", "")

	code, out := f.call(t, "POST", "/api/oidc/clients",
		`{"upstream": "http://app.invalid", "confidential": false, "signInRoutes": ["chosen", "bare", "elsewhere", "ghost"]}`, f.rootC)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, out)
	}
	var created oidcClientIssued
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatal(err)
	}
	if strings.Join(created.SwitchedRoutes, " ") != "chosen bare" || len(created.NotSwitched) != 2 {
		t.Fatalf("switched %q, not switched %q", created.SwitchedRoutes, created.NotSwitched)
	}

	identity := func(id string) string {
		t.Helper()
		r, err := f.api.st.GetRoute(ctx, id)
		if err != nil || r.Identity == nil {
			t.Fatalf("route %s: %+v %v", id, r.Identity, err)
		}
		b, err := json.Marshal(r.Identity)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got, want := identity("chosen"), `{"mechanism":"oidc",`+
		`"attributes":[{"field":"username","as":"login"},{"field":"roles","expr":"{{.Roles | join \" \"}}"},{"field":"badge"}],`+
		`"client":"app.invalid","fixed":[{"name":"tier","value":"gold"}],"issuer":"https://issuer.example.com"}`; got != want {
		t.Errorf("the route that had chosen its facts:\n got %s\nwant %s", got, want)
	}
	// Every fact: the currency is a preference nobody switched on, so it
	// carries nothing and is not sent.
	if got, want := identity("bare"), `{"mechanism":"oidc","attributes":[`+
		`{"field":"username","as":"preferred_username"},{"field":"userid"},{"field":"fullname","as":"name"},`+
		`{"field":"tenant"},{"field":"tenantid"},{"field":"email"},{"field":"timezone"},{"field":"locale"},`+
		`{"field":"roles"},{"field":"capabilities"},{"field":"badge"},{"field":"region"}],"client":"app.invalid"}`; got != want {
		t.Errorf("the route that declared nothing:\n got %s\nwant %s", got, want)
	}
	if r, err := f.api.st.GetRoute(ctx, "elsewhere"); err != nil || r.Identity != nil {
		t.Errorf("a route of another upstream was touched: %+v %v", r.Identity, err)
	}

	// With a single tenant its facts say nothing, and neither do its own
	// fields; a preference follows its switch.
	if err := f.api.st.SetTenancy(ctx, store.TenancySingle); err != nil {
		t.Fatal(err)
	}
	if err := f.api.st.SetSetting(ctx, store.SettingAccountPreferences, store.AccountPreferences{Currency: true}); err != nil {
		t.Fatal(err)
	}
	var fields []string
	for _, a := range f.api.everyFact(ctx) {
		fields = append(fields, a.Field)
	}
	if got, want := strings.Join(fields, " "), "username userid fullname email currency locale roles capabilities badge"; got != want {
		t.Errorf("every fact of a single-tenant installation:\n got %s\nwant %s", got, want)
	}
}

// The routes of a client are said again on an edit: the list is all the
// routes that sign people in through it. One added takes the mechanism and
// keeps the facts it had chosen, even while it forwarded nothing; one left
// out lets the mechanism go and keeps its facts for the day it is ticked
// again. An edit that does not say the routes moves none.
func TestTheRoutesOfAClientAreSaidAgainOnAnEdit(t *testing.T) {
	f := setupEE(t)
	ctx := context.Background()
	route := func(id, path, upstream, identity string) {
		t.Helper()
		body := fmt.Sprintf(`{"name": %q, "order": 1, "enabled": true, "upstream": %q,
  "predicates": [{"type": "path", "args": {"patterns": [%q]}}]%s}`, id, upstream, path, identity)
		if code, out := f.call(t, "PUT", "/api/routes/"+id, body, f.rootC); code != http.StatusOK {
			t.Fatalf("route %s: %d %s", id, code, out)
		}
	}
	identity := func(id string) string {
		t.Helper()
		r, err := f.api.st.GetRoute(ctx, id)
		if err != nil {
			t.Fatalf("route %s: %v", id, err)
		}
		if r.Identity == nil {
			return "none"
		}
		b, err := json.Marshal(r.Identity)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// "first" signs in from the start. "second" forwards nothing, and
	// remembers four facts somebody had chosen for it.
	const four = `"attributes":[{"field":"username","as":"preferred_username"},{"field":"fullname","as":"name"},{"field":"email"},{"field":"roles"}]`
	route("first", "/first/**", "http://app.invalid", "")
	route("second", "/second/**", "http://app.invalid", `, "identity": {`+four+`}`)
	route("elsewhere", "/elsewhere/**", "http://other.invalid", "")
	if got, want := identity("second"), `{`+four+`}`; got != want {
		t.Fatalf("a route keeps the facts it declares without a mechanism:\n got %s\nwant %s", got, want)
	}
	if code, out := f.call(t, "POST", "/api/oidc/clients",
		`{"upstream": "http://app.invalid", "confidential": false, "signInRoutes": ["first"]}`, f.rootC); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/routes/first", `{"name": "first", "order": 1, "enabled": true, "upstream": "http://app.invalid",
  "predicates": [{"type": "path", "args": {"patterns": ["/first/**"]}}],
  "identity": {"mechanism": "oidc", "attributes": [{"field": "username", "as": "login"}], "issuer": "https://issuer.example.com"}}`, f.rootC); code != http.StatusOK {
		t.Fatalf("first, with a choice of its own: %d %s", code, out)
	}
	const firstKeeps = `"attributes":[{"field":"username","as":"login"}]`

	// An edit that does not say the routes moves none. The body is the whole
	// client, as the console sends it.
	if code, out := f.call(t, "PUT", "/api/oidc/clients/app.invalid", `{"upstream": "http://app.invalid", "audience": "orders"}`, f.rootC); code != http.StatusOK ||
		strings.Contains(out, "notSwitched") {
		t.Fatalf("an edit of the client alone: %d %s", code, out)
	}
	if got := identity("first"); !strings.Contains(got, `"mechanism":"oidc"`) {
		t.Fatalf("an edit that says nothing of the routes moved one: %s", got)
	}

	// The other route instead: the first lets the mechanism go and keeps what
	// it declares, the second takes it with the four facts it remembered.
	code, out := f.call(t, "PUT", "/api/oidc/clients/app.invalid",
		`{"upstream": "http://app.invalid", "audience": "orders", "signInRoutes": ["second", "elsewhere"]}`, f.rootC)
	if code != http.StatusOK || !strings.Contains(out, "elsewhere: it does not forward to") {
		t.Fatalf("the routes said again: %d %s", code, out)
	}
	if got, want := identity("first"), `{`+firstKeeps+`,"issuer":"https://issuer.example.com"}`; got != want {
		t.Errorf("the route left out:\n got %s\nwant %s", got, want)
	}
	if got, want := identity("second"), `{"mechanism":"oidc",`+four+`,"client":"app.invalid"}`; got != want {
		t.Errorf("the route added:\n got %s\nwant %s", got, want)
	}
	if got := identity("elsewhere"); got != "none" {
		t.Errorf("a route of another application was touched: %s", got)
	}

	// Back, and none: the facts are still there each time.
	if code, out := f.call(t, "PUT", "/api/oidc/clients/app.invalid", `{"upstream": "http://app.invalid", "signInRoutes": ["first", "second"]}`, f.rootC); code != http.StatusOK {
		t.Fatalf("both: %d %s", code, out)
	}
	if got, want := identity("first"), `{"mechanism":"oidc",`+firstKeeps+`,"client":"app.invalid","issuer":"https://issuer.example.com"}`; got != want {
		t.Errorf("the route ticked again:\n got %s\nwant %s", got, want)
	}
	if code, out := f.call(t, "PUT", "/api/oidc/clients/app.invalid", `{"upstream": "http://app.invalid", "signInRoutes": []}`, f.rootC); code != http.StatusOK {
		t.Fatalf("none: %d %s", code, out)
	}
	if got, want := identity("second"), `{`+four+`}`; got != want {
		t.Errorf("no route signs in any more:\n got %s\nwant %s", got, want)
	}
	// And the client can then be deleted: no route signs people in through it.
	if code, out := f.call(t, "DELETE", "/api/oidc/clients/app.invalid", "", f.rootC); code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", code, out)
	}
}
