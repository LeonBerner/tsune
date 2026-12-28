# 0036: The public site is static files, and a placeholder for now

*   **Status:** Accepted
*   **Date:** 2026-12-26
*   **Issue:** [#793](https://github.com/LeonBerner/tsune/issues/793)

## Context

The product has a new name ([ADR 0039](0039-the-product-is-tsune.md)) and gets a new look
([#913](https://github.com/LeonBerner/tsune/issues/913)). The public site at <https://tsune.dev/> had the old
name, the old mark and the old look on each page. The new landing page is not ready.

A public site is also something to attack. Its visitors can copy a command that installs a program on their
machines.

## Decision

### Static files from Astro

- **Astro builds the site from `site/`.** Astro writes plain HTML pages, and sends no script unless a page
  asks for one. The site has its own `package.json` and lockfile.
- **The site is not part of the `tsune` binary.** A release does not contain it, and the control plane never
  serves it.
- **One file holds the address.** `site` in `site/astro.config.js` is the only place in `site/` that names the
  address of the site. Every internal link takes the base path from the configuration, so the site can move.
- **The site keeps the rules below**, and the build checks them. The checks are an Astro integration in
  `site/checks/`, so no build can leave them out.

### Rules for a static site

| Rule | Why |
| --- | --- |
| The build output is static. The Astro configuration has no server adapter and no on-demand page | No code of ours runs on a server |
| No page has a form, an iframe or a cookie | The site takes no data and keeps none |
| Every script, style, font and picture comes from the site itself | Another host cannot change the page |
| Every page has a Content Security Policy that allows only the site's own files. Inline code needs a hash | Injected code does not run |
| No script puts text from the address or from a search into the page as HTML | A link cannot carry an attack |
| If a page shows the install command, it is the same as the one in `README.md` | This command is what an attacker would most like to change |

Some checks are stricter than the rule, because a program can then decide them:

- A script cannot use `innerHTML` or a similar call at all, whatever text it writes.
- An inline event handler or a `style` attribute fails, although a policy could allow one by hash.
- A script cannot hold an install command. A button that copies the command must read it from the page.

### The build

- `npm ci --ignore-scripts` installs the packages from the lockfile. No package needs its install script.
  Only `fsevents` has one, and it arrives with a binary for macOS.
- `parse5` reads a page as a browser does, so a check sees the same elements as a visitor. A pattern over the
  text of the page would miss some.
- The build gets no secrets.

### One page for now

- **The site is one page and a 404 page.** The page has the mark, the name Tsune and one sentence.
- **The guides leave the site, and so does their search.** They stay in `docs/`, and people read them on
  GitHub. The web app, the control plane, the runner and `scripts/setup-vm.sh` link to them there.
- **Starlight and the packages of the guides leave with them.**
- **The site shares no file with the web app.** It shares no components and no styles, because a dense app and a
  public page change for different reasons. It also has the colours of the new look, which the app does not have
  yet.
- **The page needs no install command.**

## Alternatives

- **Serve the site from the control plane.** The site would then share a process with the jobs and the
  credentials of a team, and would need a server.
- **Write the pages by hand.** That works for a landing page. Guides need Markdown, navigation and search, and
  Astro has a docs framework for them.
- **Render the guides with the web app.** A visitor would download a React app to read text.
- **Keep the guides beside the new page.** They would keep the old name and the old look in public, one
  click from the new ones.
- **Change the guides to the new look now.** That is part of #793, and it needs the new design system first.
- **Take the site away.** The address would then show an error page of GitHub.

## Consequences

- GitHub Pages cannot send headers of our own, so the policy is in a `<meta>` tag. Such a tag cannot stop
  another site from framing a page. The risk is small, because the site has nothing to sign in to or to
  submit.
- Astro adds the hashes of its own small scripts to the policy of every page, even when the page does not use
  them. They allow only those exact scripts.
- The Astro dev server sends no policy and runs no check of the pages. `just site-build` does both.
- A feature that needs a server, a form or another host needs a decision first.
- An old link to `https://tsune.dev/docs/` shows the 404 page.
- A link to a guide on GitHub shows the guide of `main`, as the site did.
- The guides have no search of their own until they come back. GitHub can search the files.
- The old code of the site is in the history, up to commit `c46b7510`. It is the start for the guides in
  #793, and that change needs a new record. Record 0030, which that commit still has, says how the site drew the
  guides and searched them.
