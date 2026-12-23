package forge

import (
	"fmt"
	"strings"
	"testing"
)

func TestWhichForge(t *testing.T) {
	hosts := Hosts{GitHub: "GHE.example.com", GitLab: "git.example.com", AzureDevOps: "tfs.example.com"}
	const az = "Azure DevOps https://dev.azure.com/shop "
	for _, tt := range []struct{ url, want string }{
		{"https://github.com/shop/cart.git", "GitHub github.com shop cart"},
		{"https://github.com/shop/cart", "GitHub github.com shop cart"},
		{"https://ann:pass@github.com/shop/cart/", "GitHub github.com shop cart"},
		{"git@github.com:shop/cart.git", "GitHub github.com shop cart"},
		{"github.com:shop/cart", "GitHub github.com shop cart"},
		{"ssh://git@GitHub.com:22/shop/cart", "GitHub github.com shop cart"},
		{"ssh://git@ssh.github.com:443/shop/cart.git", "GitHub github.com shop cart"},
		{"git@ghe.example.com:shop/cart.git", "GitHub ghe.example.com shop cart"},
		{"https://gitlab.com/shop/web/cart.git", "GitLab gitlab.com  shop/web/cart"},
		{"https://Git.Example.com:8443/shop/cart", "GitLab git.example.com  shop/cart"},

		{"https://shop@dev.azure.com/shop/Web%20Shop/_git/cart", az + "Web Shop cart"},
		{"https://dev.azure.com/shop/_git/cart", az + "cart cart"},
		{"git@ssh.dev.azure.com:v3/shop/web/cart", az + "web cart"},
		{"shop@vs-ssh.visualstudio.com:v3/shop/web/cart", az + "web cart"},
		{"https://shop.visualstudio.com/web/_git/cart", "Azure DevOps https://shop.visualstudio.com web cart"},
		{"https://shop.visualstudio.com/DefaultCollection/web/_git/cart", "Azure DevOps https://shop.visualstudio.com web cart"},
		{"http://dev.azure.com:80/shop/web/_git/cart", az + "web cart"},
		{"http://shop.visualstudio.com/web/_git/cart", "Azure DevOps https://shop.visualstudio.com web cart"},
		{"http://tfs.example.com/main/web/_git/cart", "Azure DevOps http://tfs.example.com/main web cart"},
		{"https://shop.visualstudio.com/_git/cart", "Azure DevOps https://shop.visualstudio.com cart cart"},
		{"https://tfs.example.com:8080/tfs/main/web/_git/cart", "Azure DevOps https://tfs.example.com:8080/tfs/main web cart"},

		// Only the host chooses the forge.
		{"https://example.com/github.com/cart", ""},
		{"git@example.com:gitlab/cart.git", ""},
		{"https://github.com.example.com/shop/cart", ""},
		{"https://notgithub.com/shop/cart", ""},
		{"https://github.com@example.com/shop/cart", ""},
		{`https://example.com\@github.com/shop/cart`, "GitHub github.com shop cart"}, // as git reads it
		{`https://github.com\.example.com/shop/cart`, ""},
		{"https://visualstudio.com/web/_git/cart", ""},

		{"", ""},
		{"/srv/github.com/shop/cart", ""},
		{"./github.com:shop/cart", ""},
		{"file:///github.com/shop/cart", ""},
		{"ext::sh -c touch% x", ""},
		{"https://github.com/shop", ""},
		{"https://github.com/shop/.git", ""},
		{"https://github.com/shop/cart/more", ""},
		{"https://github.com/../cart", ""},
		{"https://github.com/%2e%2e/cart", ""},
		{"https://github.com/shop%2Fcart/x", ""},
		{"https://github.com/sh\x1bop/cart", ""},
		{"https://github.com/sh%1Bop/cart", ""},
		{"https://a\x1bn@github.com/shop/cart", ""},
		{"https://github.com/sh%zzop/cart", ""},
		{"https://github.com/shop/cart\nx", ""},
		{"https://-github.com/shop/cart", ""},
		{"https://github.com:x/shop/cart", ""},
		{"https://dev.azure.com/shop/web/cart", ""},
		{"https://dev.azure.com/_git/cart", ""},
		// az would read this file.
		{"https://dev.azure.com/shop/@web/_git/cart", ""},
		{"https://dev.azure.com/shop/web/_git/@cart", ""},
	} {
		got := ""
		if r, ok := parseRemote(tt.url); ok {
			if f, at, ok := hosts.on(r); ok {
				got = fmt.Sprintf("%s %s %s %s", f, at.site, at.owner, at.name)
			}
		}
		if got != tt.want {
			t.Errorf("%q: got %q, want %q", tt.url, got, tt.want)
		}
		if strings.Contains(got, "pass") {
			t.Errorf("%q: the password is in %q", tt.url, got)
		}
	}
	// A host that is not set matches none.
	if r, _ := parseRemote("https://git.example.com/shop/cart"); true {
		if f, _, ok := (Hosts{}).on(r); ok {
			t.Errorf("without settings it is on %s", f)
		}
	}
	if _, _, ok := (Hosts{}).on(remote{}); ok {
		t.Error("no remote is on a forge")
	}
}

func TestLinkParts(t *testing.T) {
	for in, want := range map[string][2]string{
		"https://example.com":              {"https://example.com", ""},
		"https://example.com:8080/a/b?c#d": {"https://example.com:8080", "/a/b?c#d"},
		"http://example.com?a=https://b/":  {"http://example.com", "?a=https://b/"},
		"":                                 {"", ""},
	} {
		if host, rest := ParseLink(in).Parts(); host != want[0] || rest != want[1] {
			t.Errorf("%q has %q and %q", in, host, rest)
		}
	}
}

func TestLink(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"https://github.com/shop/cart/pull/7#note_1", "https://github.com/shop/cart/pull/7#note_1"},
		{"http://ci.example.com/é", "http://ci.example.com/%C3%A9"},
		{"https://example.com/a'b\"c$(d)`e`;f&g|h<i>/é?x=1&y=$z;'#(k)&", "https://example.com/a%27b%22c%24%28d%29%60e%60%3Bf%26g%7Ch%3Ci%3E/%C3%A9?x=1&y=%24z%3B%27#%28k%29&"},
		{"https://example.com/a%20b%2Fc?q=%26", "https://example.com/a%20b%2Fc?q=%26"},
		{"https://[::1]:8080/x", "https://[::1]:8080/x"},
		{"https://a$(b).example.com/", ""},
		{"https://a&b/", ""},
		{"file:///etc/passwd", ""},
		{"javascript:alert(1)", ""},
		{"-x", ""},
		{"https://github.com@example.com/", ""},
		{"https:///x", ""},
		{"https://example.com/\x1b]0;x", ""},
		{"https://exa\u202emple.com/", "https://exa%E2%80%AEmple.com/"},
		{"", ""},
	} {
		if got := link(tt.in).String(); got != tt.want {
			t.Errorf("%q: got %q, want %q", tt.in, got, tt.want)
		}
	}
}
