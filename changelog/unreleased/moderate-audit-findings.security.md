- **`pnpm audit` reports nothing in either lockfile.** The moderate and low findings left after
  the high and critical ones are cleared too.
- **Next.js 16.4.6,** from 16.4.2, with `eslint-config-next` beside it - seven moderate
  advisories. **Astro 7.5.3 and `@astrojs/node` 11.2.2,** with the `@astrojs/language-server`
  2.17.5 that `astro check` needs beside the new compiler.
- **Refreshed inside the ranges asked for:** `hono` and `@hono/node-server`, `semver`, `terser`,
  `postcss-selector-parser`, and `eslint` 10.17 and `typescript-eslint` 8.77 for the `minimatch`
  they bring.
- **Overridden, as the parent's range stops short of the fix:** `css-what` 8.1.0 under `svgo` and
  `css-select`, `glob` 14 under `@sentry/bundler-plugins` and `@lingui/cli`, and `minimatch` 11
  under `graphql-config`. Each is named with its parent in the `pnpm-workspace.yaml` it sits in.
