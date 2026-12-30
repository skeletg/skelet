package gates

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A tree holding a small copy of everything the contracts gate reads, every contract kept, in a git repo whose main
// has no proto yet
func contractTree(t *testing.T) string {
	t.Helper()
	root := repoTreeBare(t)
	put(t, root, map[string]string{
		blockkit: "// SYNC SENTINEL: types agree with apps/dashboard/src/features/cms/page-blocks.ts\npackage blockkit\n\nconst (\n" +
			"\tTypeHero   = \"hero\"\n\tTypeText   = \"text\"\n\tTypeRef    = \"ref\"\n)\n\nvar BuiltinTypes = map[string]bool{\n\tTypeHero: true, TypeText: true,\n\tTypeRef: true,\n}\n",
		dashBlocks:                        "export const BLOCKS = [\n  {\n    type: 'hero',\n  },\n  {\n    type: 'text',\n  },\n  {\n    type: 'ref',\n  },\n]\n",
		"apps/channels/shop/package.json": "{}",
		"apps/channels/shop/app/components/cms/CmsBlocks.tsx": "const REGISTRY: Record<string, BlockRenderer> = {\n  hero: Hero,\n  text: Text,\n};\n",
		responseCache:                   "var frontCacheableOps = map[string]bool{\n\t\"Products\": true,\n\t\"Menu\": true,\n}\n",
		publicOps:                       "export const PUBLIC_OPS = new Set([\n  \"Menu\",\n  \"Products\",\n])\n",
		frontDeadline:                   "package wiring\n\nvar frontFieldDeadlines = map[string]time.Duration{\n\t// the gateway\n\t\"placeOrder\":     checkoutFieldDeadline,\n\t\"setCartDetails\": checkoutFieldDeadline,\n}\n",
		slowWrites:                      "// held equal to the backend's list\nexport const SLOW_WRITES = new Set([\n  \"setCartDetails\",\n  \"placeOrder\",\n]);\n",
		assistantGo:                     "package shoptools\n\nvar privatePages = []string{\"account\", \"checkout\"}\n",
		assistantPage:                   "const PRIVATE_PAGES = new Set([\"checkout\", \"account\"]);\n",
		dashLexical + "/image.tsx":      "class ImageNode {\n  static getType() {\n    return 'image'\n  }\n}\n",
		dashLexical + "/structured.tsx": "type StructuredBlockType =\n  | 'pros-cons'\n  | 'faq'\n\nexport {}\n",
		"apps/channels/shop/app/lib/lexical-render.tsx": "switch (t) {\n  case \"image\":\n  case \"pros-cons\":\n  case \"faq\":\n}\n",
		dashOptVis:                    "export function visible(o: { a?: string }) {\n  return o.a === \"x\"; // shown when x\n}\n",
		pkgOptVis:                     "export function visible(o: {a?:string}) { return o.a === 'x' }\n",
		storefrontPkg + "/request.ts": "import { print } from \"graphql\";\nexport function request() {}\n",
		reactPkg + "/store.ts":        "import { useSyncExternalStore } from \"react\";\nimport { x } from \"@skelet/storefront-core/x\";\n",
		secHeaders:                    "package httpx\n\nconst ContentSecurityPolicy = \"default-src 'self'; \" +\n\t\"img-src 'self'\"\n\nconst PermissionsPolicy = `camera=(), geolocation=()`\n",
		dashHeaders:                   "/*\n  Content-Security-Policy: default-src 'self'; img-src 'self' {CONNECT_ORIGINS}\n  Permissions-Policy: camera=(), geolocation=()\n",
		caddyfile:                     "header Content-Security-Policy \"default-src 'self'; img-src 'self' {$UPLOAD_ORIGINS}\"\nheader Permissions-Policy \"camera=(), geolocation=()\"\n",
		"apps/backend/core/internal/rules/schema.go": "package rules\n\nvar s = `{\"x-widget\": \"segment-picker\"}`\n",
		widgetReg:  "export const FORM_WIDGETS = {\n  'segment-picker': SegmentPicker,\n}\n",
		goConsent:  "package auth\n\nvar consentValue = regexp.MustCompile(`^v2:a([01])$`)\n\nvar clickIDKeys = []string{\"gclid\", \"fbp\"}\n",
		tsConsent:  "const V2 = /^v2:a([01])$/;\n",
		tsClickIDs: "export const CLICK_IDS = [\n  { key: \"gclid\", param: \"gclid\" },\n  { key: \"fbp\", param: \"\" },\n];\n",
	})
	git(t, root, "add", "-A")
	git(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "init")
	return root
}

// repoTreeBare is a git repo on main with nothing in it
func repoTreeBare(t *testing.T) string {
	t.Helper()
	root := repoTree(t)
	git(t, root, "checkout", "-q", "-b", "main")
	return root
}

func contractsOut(t *testing.T, root string) (string, int) {
	t.Helper()
	t.Setenv("CI", "")
	var out bytes.Buffer
	code := contractCheck(root, &out)
	return out.String(), code
}

func TestContractsHealthy(t *testing.T) {
	out, code := contractsOut(t, contractTree(t))
	if code != 0 || strings.Contains(out, "FAIL") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for _, line := range []string{
		"ok    1 referenced paths resolve",
		"ok    backend BuiltinTypes == dashboard palette (3 types)",
		"ok    shop renderer covers every type but the declared gaps (ref)",
		"ok    storefront-core PUBLIC_OPS == frontCacheableOps (2 ops)",
		"ok    storefront-core SLOW_WRITES == frontFieldDeadlines (2 fields)",
		"ok    storefront-core PRIVATE_PAGES == privatePages (2 pages)",
		"ok    shop renders all 3 authored node types and variants",
		"ok    storefront-core evaluator matches the dashboard's, modulo formatting",
		"ok    packages/storefront-core imports none of next, react, react-dom, next-intl, server-only (7 files)",
		"ok    core's ParseConsent and storefront-core's parseConsent read ^v2:a([01])$",
		"ok    2 click ids on both sides",
		"ok    packages/storefront-react imports none of next, next-intl (1 files)",
		"ok    Content-Security-Policy matches " + dashHeaders,
		"ok    Permissions-Policy matches " + caddyfile,
		"ok    all 1 requested widgets are registered",
		"ok    main has no proto yet",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("no %q in:\n%s", line, out)
		}
	}
}

func TestContractFailures(t *testing.T) {
	cases := []struct {
		name string
		edit map[string]string
		want string
	}{
		{"a SYNC comment naming a moved file", map[string]string{"x.go": "// SYNC: see apps/gone/file.ts\n"},
			"FAIL  SYNC comment points at a path that doesn't exist: apps/gone/file.ts"},
		{"a palette that drifted", map[string]string{dashBlocks: "    type: 'hero',\n    type: 'text',\n"},
			"FAIL  backend BuiltinTypes != dashboard palette"},
		{"a storefront missing a renderer", map[string]string{"apps/channels/shop/app/components/cms/CmsBlocks.tsx": "const REGISTRY: Record<string, BlockRenderer> = {\n  hero: Hero,\n};\n"},
			"FAIL  shop has no renderer for backend type 'text'"},
		{"a storefront rendering a type the backend rejects", map[string]string{"apps/channels/shop/app/components/cms/CmsBlocks.tsx": "const REGISTRY: Record<string, BlockRenderer> = {\n  hero: Hero,\n  text: Text,\n  video: Video,\n};\n"},
			"FAIL  shop renders types the backend rejects: video"},
		{"a public op the backend doesn't cache", map[string]string{publicOps: "new Set([\n  \"Menu\",\n  \"Products\",\n  \"Cart\",\n])\n"},
			"FAIL  storefront-core PUBLIC_OPS != frontCacheableOps"},
		{"a slow write only the backend lists", map[string]string{slowWrites: "export const SLOW_WRITES = new Set([\n  \"setCartDetails\",\n]);\n"},
			"FAIL  storefront-core SLOW_WRITES != frontFieldDeadlines"},
		{"a slow write only the storefront lists", map[string]string{slowWrites: "export const SLOW_WRITES = new Set([\n  \"setCartDetails\",\n  \"placeOrder\",\n  \"applyCoupon\",\n]);\n"},
			"FAIL  storefront-core SLOW_WRITES != frontFieldDeadlines"},
		{"a deadline list that moved", map[string]string{frontDeadline: "package wiring\n"},
			"FAIL  frontFieldDeadlines extraction came back empty"},
		{"a private page only the storefront knows", map[string]string{assistantPage: "const PRIVATE_PAGES = new Set([\"checkout\", \"account\", \"wishlist\"]);\n"},
			"FAIL  storefront-core PRIVATE_PAGES != privatePages"},
		{"an authored node with no case", map[string]string{"apps/channels/shop/app/lib/lexical-render.tsx": "case \"image\":\ncase \"faq\":\n"},
			"FAIL  shop has no case for: pros-cons"},
		{"an evaluator that changed meaning", map[string]string{pkgOptVis: "export function visible(o: {a?:string}) { return o.a !== 'x' }\n"},
			"FAIL  storefront-core evaluator has diverged"},
		{"a core module reaching for Next", map[string]string{storefrontPkg + "/read.ts": "import { cookies } from \"next/headers\";\n"},
			"FAIL  packages/storefront-core/read.ts imports next/headers"},
		{"a core type tied to React", map[string]string{storefrontPkg + "/types.ts": "import type { ReactNode } from 'react';\n"},
			"FAIL  packages/storefront-core/types.ts imports react"},
		{"a shared hook reaching for Next", map[string]string{reactPkg + "/nav.ts": "const m = await import(\"next/navigation\");\n"},
			"FAIL  packages/storefront-react/nav.ts imports next/navigation"},
		{"a core depending on React", map[string]string{storefrontPkg + "/package.json": `{"peerDependencies": {"react": "catalog:"}}`},
			"FAIL  packages/storefront-core/package.json lists react in peerDependencies"},
		{"an edge CSP edited by hand", map[string]string{caddyfile: "header Content-Security-Policy \"default-src *\"\nheader Permissions-Policy \"camera=(), geolocation=()\"\n"},
			"FAIL  Content-Security-Policy differs between " + secHeaders + " and " + caddyfile},
		{"a widget nobody registered", map[string]string{"apps/backend/core/internal/rules/more.go": "package rules\n\nvar t = `{\"x-widget\": \"ghost\"}`\n"},
			"FAIL  Go schemas ask for widgets the dashboard does not register: ghost"},
		{"an extractor that finds nothing", map[string]string{responseCache: "package wiring\n"},
			"FAIL  frontCacheableOps extraction came back empty"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := contractTree(t)
			put(t, root, c.edit)
			git(t, root, "add", "-A")
			out, code := contractsOut(t, root)
			if code != 1 || !strings.Contains(out, c.want) {
				t.Errorf("exit %d, want %q in:\n%s", code, c.want, out)
			}
		})
	}
}

// A package file that moved fails rather than skipping; a checkout without the package at all has nothing to check
func TestAMovedPackageFileFails(t *testing.T) {
	for _, f := range []string{publicOps, pkgOptVis} {
		root := contractTree(t)
		if err := os.Remove(filepath.Join(root, f)); err != nil {
			t.Fatal(err)
		}
		if out, code := contractsOut(t, root); code != 1 || !strings.Contains(out, "FAIL  "+f+" is gone but "+storefrontPkg+" is here") {
			t.Errorf("%s: exit %d:\n%s", f, code, out)
		}
	}
	root := contractTree(t)
	if err := os.RemoveAll(filepath.Join(root, storefrontPkg)); err != nil {
		t.Fatal(err)
	}
	if out, code := contractsOut(t, root); code != 0 || !strings.Contains(out, "--    no "+storefrontPkg+" in this checkout") {
		t.Errorf("no package: exit %d:\n%s", code, out)
	}
}

// A Caddyfile that moved fails rather than skipping - only a genuinely absent one is a fork's choice
func TestAMovedCaddyfileFails(t *testing.T) {
	root := contractTree(t)
	raw, _ := os.ReadFile(filepath.Join(root, caddyfile))
	put(t, root, map[string]string{"deploy/edge/Caddyfile": string(raw)})
	_ = os.Remove(filepath.Join(root, caddyfile))
	git(t, root, "add", "-A")
	if out, code := contractsOut(t, root); code != 1 || !strings.Contains(out, "is missing but a Caddyfile is tracked at deploy/edge/Caddyfile") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// A click id only the storefront stores, or a consent format changed on one side, fails the check
func TestContractsCatchConsentDrift(t *testing.T) {
	root := contractTree(t)
	put(t, root, map[string]string{
		tsConsent:  "const V2 = /^v3:a([01])$/;\n",
		tsClickIDs: "export const CLICK_IDS = [\n  { key: \"gclid\", param: \"gclid\" },\n  { key: \"awc\", param: \"awc\" },\n  { key: \"fbp\", param: \"\" },\n];\n",
	})
	out, code := contractsOut(t, root)
	if code == 0 || !strings.Contains(out, "consent patterns differ") || !strings.Contains(out, "click ids differ") {
		t.Fatalf("drift passed, exit %d:\n%s", code, out)
	}
}
