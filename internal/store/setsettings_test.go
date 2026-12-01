package store

import (
	"context"
	"testing"

	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// The settings of one request are written whole or not at all: a failure on
// the last one leaves the first ones as they were.
func TestSetSettingsIsOneTransaction(t *testing.T) {
	st, err := OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.SetSetting(ctx, SettingSessionTTL, "PT30M"); err != nil {
		t.Fatal(err)
	}

	// A value JSON cannot encode fails the last write.
	err = st.SetSettings(ctx,
		Setting{Key: SettingSessionTTL, Value: "PT4H"},
		Setting{Key: SettingPagesScheme, Value: make(chan int)},
	)
	if err == nil {
		t.Fatal("a value that cannot be encoded was written")
	}
	var ttl string
	if err := st.GetSetting(ctx, SettingSessionTTL, &ttl); err != nil {
		t.Fatal(err)
	}
	if ttl != "PT30M" {
		t.Fatalf("the first setting was saved although the request failed: %q", ttl)
	}

	if err := st.SetSettings(ctx,
		Setting{Key: SettingSessionTTL, Value: "PT4H"},
		Setting{Key: SettingPagesScheme, Value: "dark"},
	); err != nil {
		t.Fatal(err)
	}
	var scheme string
	_ = st.GetSetting(ctx, SettingSessionTTL, &ttl)
	_ = st.GetSetting(ctx, SettingPagesScheme, &scheme)
	if ttl != "PT4H" || scheme != "dark" {
		t.Fatalf("saved: ttl %q, scheme %q", ttl, scheme)
	}
}
