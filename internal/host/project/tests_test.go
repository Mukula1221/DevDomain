package project

import (
	"path/filepath"
	"testing"

	"devdomain/internal/host/scan"
)

func TestIsTest(t *testing.T) {
	root := tree(t, map[string]string{
		"shop/.git/HEAD":                     "ref: refs/heads/main\n",
		"shop/package.json":                  `{}`,
		"shop/server.mjs":                    "",
		"shop/test/e2e/run.js":               "",
		"shop/node_modules/x/test/server.js": "",
		"shop/src/Api/Api.csproj":            `<Project Sdk="Microsoft.NET.Sdk.Web"><PackageReference Include="xunit.abstractions.fake" /></Project>`,
		"shop/tests/TryRelease/T.csproj":     `<Project Sdk="Microsoft.NET.Sdk" />`,
		"shop/src/Mail.Specs/M.csproj":       `<Project><PackageReference Include="xunit.v3" /></Project>`,
		"shop/src/Old.Specs/O.csproj":        `<Project><PackageReference Include="Microsoft.NET.Test.Sdk" Version="18" /></Project>`,
		"shop/src/Flag.Specs/F.csproj":       `<Project><IsTestProject>true</IsTestProject></Project>`,
		"shop/contest/package.json":          `{}`,
	})
	shop := filepath.Join(root, "shop")
	for name, c := range map[string]struct {
		server, folder, command string
		want                    bool
	}{
		"一般的 server":        {".", "", "node server.mjs --port 3000", false},
		"tests 資料夾裡的專案":     {"tests/TryRelease", "", "TryRelease.exe serve", true},
		"用到 xUnit":          {"src/Mail.Specs", "", "Mail.Specs.exe", true},
		"用到 Test.Sdk":       {"src/Old.Specs", "", "dotnet test", true},
		"寫明是測試專案":           {"src/Flag.Specs", "", "dotnet Flag.dll", true},
		"編譯好的測試程式":          {"artifacts/try-1/app", "", `"C:\work\shop\artifacts\try-1\app\Shop.App.Tests.exe" --port 0`, true},
		"用 dotnet 執行編譯好的":   {"artifacts/try-1", "", "dotnet app/Shop.IntegrationTests.dll", true},
		"程式名稱剛好有 test":      {"artifacts/web", "", "Shop.Contest.exe", false},
		"參數是測試程式":           {".", "", "node server.mjs Shop.Tests.exe", false},
		"網站專案":              {"src/Api", "", "Api.exe", false},
		"名稱裡剛好有 test":       {"contest", "", "node server.js", false},
		"執行 test 裡的檔案":      {".", "", "node test/e2e/run.js", true},
		"Windows 的寫法":       {".", "", `node test\e2e\run.js`, true},
		"完整路徑":              {".", "", `node "` + filepath.Join(shop, "test", "e2e", "run.js") + `"`, true},
		"在 test 裡執行":        {".", "test/e2e", "node run.js", true},
		"套件自己的 test":        {".", "", "node node_modules/x/test/server.js", false},
		"參數裡提到 test":        {".", "", "node server.mjs --data test/fixtures/a.js", false},
		"專案放在叫 tests 的資料夾裡": {".", "", `node "` + filepath.Join(filepath.Dir(root), "tests", "x.js") + `"`, false},
	} {
		p := scan.Process{Folder: filepath.Join(shop, filepath.FromSlash(c.folder)), Command: c.command}
		if got := IsTest(Place{Main: shop, Root: shop, Server: c.server}, p); got != c.want {
			t.Errorf("%s：得到 %v", name, got)
		}
	}
}
