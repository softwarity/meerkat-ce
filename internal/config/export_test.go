package config

// AssetDirName is where a Split puts the media, for the test that holds the
// git layout equal to the bundle's (layout_test.go, in package config_test).
// Nothing outside the tests asks for it.
func AssetDirName() string { return assetDir }
