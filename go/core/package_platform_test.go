package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageManifestPlatformHelpers(t *testing.T) {
	m := PackageManifest{
		Name:             "greet",
		Platforms:        []string{"windows-x64", "linux-amd64"},
		LinkLibs:         []string{"greet"},
		PlatformLinkLibs: map[string][]string{"windows-amd64": {"ws2_32"}, "any": {"m"}},
	}
	if !m.SupportsPlatform("windows-amd64") || !m.SupportsPlatform("linux-amd64") {
		t.Errorf("manifest should support declared platforms")
	}
	if m.SupportsPlatform("darwin-arm64") {
		t.Errorf("manifest should not support darwin-arm64")
	}
	winLibs := m.LinkLibsForPlatform("windows-amd64")
	for _, want := range []string{"greet", "ws2_32", "m"} {
		if !containsString(winLibs, want) {
			t.Errorf("windows link libs = %v, missing %q", winLibs, want)
		}
	}
	linuxLibs := m.LinkLibsForPlatform("linux-amd64")
	if !containsString(linuxLibs, "greet") || !containsString(linuxLibs, "m") || containsString(linuxLibs, "ws2_32") {
		t.Errorf("linux link libs = %v", linuxLibs)
	}

	legacy := PackageManifest{Name: "old"}
	if got := legacy.PlatformsOrDefault(); len(got) != 1 || got[0] != PlatformAny {
		t.Errorf("legacy PlatformsOrDefault = %v, want [any]", got)
	}
	if !legacy.SupportsPlatform("anything") {
		t.Errorf("legacy package should support any platform")
	}
}

func createPlatformTestPackage(t *testing.T, pm *PackageManager) string {
	t.Helper()
	src := t.TempDir()
	writeTestFile(t, filepath.Join(src, "manifest.json"), `{
  "name": "greet", "version": "1.0.0",
  "link_libs": ["greet"],
  "platforms": ["linux-amd64", "windows-amd64"],
  "platform_link_libs": {"windows-amd64": ["ws2_32"]}
}`)
	writeTestFile(t, filepath.Join(src, "include", "greet.h"), "// greet\n")
	writeTestFile(t, filepath.Join(src, "lib", "linux-amd64", "debug", "libgreet.a"), "linux-debug")
	writeTestFile(t, filepath.Join(src, "lib", "linux-amd64", "release", "libgreet.a"), "linux-release")
	writeTestFile(t, filepath.Join(src, "lib", "windows-amd64", "debug", "greet.lib"), "win-debug")
	writeTestFile(t, filepath.Join(src, "lib", "windows-amd64", "release", "greet.lib"), "win-release")
	file, err := pm.CreatePackageWithOptions(src, CreateOptions{Force: true})
	if err != nil {
		t.Fatalf("CreatePackageWithOptions: %v", err)
	}
	return file
}

func TestInstallPlatformSpecificPackage(t *testing.T) {
	pm := setupRepo(t)
	createPlatformTestPackage(t, pm)

	parent := t.TempDir()
	full, err := CreateProject("CrossDep", parent)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}

	cfg := proj.Config()
	cfg.Platforms = []string{"linux-amd64", "windows-amd64"}
	cfg.TargetPlatform = "windows-amd64"
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	if _, err := pm.InstallToProject(proj, Dependency{Name: "greet", Version: "1.0.0"}); err != nil {
		t.Fatalf("install windows target: %v", err)
	}
	winLib := filepath.Join(full, "lib", "windows-amd64", "debug", "greet.lib")
	data, err := os.ReadFile(winLib)
	if err != nil || string(data) != "win-debug" {
		t.Errorf("windows lib = %q, %v; want win-debug", data, err)
	}
	if _, err := os.Stat(filepath.Join(full, "lib", "windows-amd64", "debug", "libgreet.a")); !os.IsNotExist(err) {
		t.Errorf("linux lib must not be installed for windows target")
	}
	reloaded, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}
	libs := reloaded.Config().LegacyDeps.Libs
	if !containsString(libs, "greet") || !containsString(libs, "ws2_32") {
		t.Errorf("deps.libs = %v, want greet and ws2_32", libs)
	}

	// 不支持目标平台的包应报错
	cfg.Platforms = []string{"darwin-arm64"}
	cfg.TargetPlatform = "darwin-arm64"
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := pm.InstallToProject(proj, Dependency{Name: "greet", Version: "1.0.0"}); err == nil || !strings.Contains(err.Error(), "does not support platform") {
		t.Errorf("unsupported platform error = %v", err)
	}
}

func TestInstallLegacyPackageFallsBackToPlatformDir(t *testing.T) {
	pm := setupRepo(t)
	src := t.TempDir()
	writeTestFile(t, filepath.Join(src, "manifest.json"), `{"name":"legacy","version":"1.0.0"}`)
	writeTestFile(t, filepath.Join(src, "lib", "debug", "liblegacy.a"), "legacy-lib")
	if _, err := pm.CreatePackageWithOptions(src, CreateOptions{Force: true}); err != nil {
		t.Fatal(err)
	}

	parent := t.TempDir()
	full, err := CreateProject("LegacyDep", parent)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}
	cfg := proj.Config()
	cfg.Platforms = []string{"linux-amd64", "windows-amd64"}
	cfg.TargetPlatform = "windows-amd64"
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	if _, err := pm.InstallToProject(proj, Dependency{Name: "legacy", Version: "1.0.0"}); err != nil {
		t.Fatalf("install legacy package: %v", err)
	}
	if _, err := os.Stat(filepath.Join(full, "lib", "windows-amd64", "debug", "liblegacy.a")); err != nil {
		t.Errorf("legacy lib should fall back to platform lib dir: %v", err)
	}
}

func TestCreatePackageDeclaresPlatforms(t *testing.T) {
	pm := setupRepo(t)
	src := t.TempDir()
	writeTestFile(t, filepath.Join(src, "manifest.json"), `{"name":"pp","version":"1.0.0"}`)
	writeTestFile(t, filepath.Join(src, "include", "pp.h"), "//\n")
	if _, err := pm.CreatePackageWithOptions(src, CreateOptions{
		Force:     true,
		Platforms: []string{"windows-x64", "Linux-AArch64"},
	}); err != nil {
		t.Fatalf("CreatePackageWithOptions: %v", err)
	}

	infos, err := pm.ListPackages()
	if err != nil {
		t.Fatal(err)
	}
	var found *PackageInfo
	for i := range infos {
		if infos[i].Manifest.Name == "pp" {
			found = &infos[i]
			break
		}
	}
	if found == nil {
		t.Fatal("package pp not found in repository")
	}
	got := found.Manifest.PlatformsOrDefault()
	if len(got) != 2 || got[0] != "windows-amd64" || got[1] != "linux-arm64" {
		t.Errorf("platforms = %v, want [windows-amd64 linux-arm64]", got)
	}
}
