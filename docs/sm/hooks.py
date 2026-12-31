"""Makes the built site easy to read for AI agents and search engines.

Every page is also published as Markdown (/selm/ as /selm.md). /llms.txt lists
the pages and /llms-full.txt holds the guides in one file. Both come from the
navigation, so they cannot fall behind the site.
"""

import json
import re
from pathlib import Path

ABOUT = (
    "Smurf is an open source command line for Docker, Helm and Terraform, made by CloudDrove. "
    "`smurf sdkr` builds, scans and pushes images, `smurf selm` deploys and checks Helm releases, "
    "`smurf stf` plans and applies Terraform, and `smurf deploy` runs a whole pipeline from `smurf.yaml`."
)
FACTS = """\
- Install: `brew install clouddrove/homebrew-tap/smurf`, the image `ghcr.io/clouddrove/smurf`, or the GitHub Action `clouddrove/smurf`
- `smurf mcp` is a read-only MCP server. Agents can inspect and diff, but not deploy
- `-o json` prints one JSON document on stdout, and logs go to stderr
- Exit codes: 0 success, 1 failure, and with `--detailed-exitcode` 2 when changes are pending
- Look before you change: `smurf selm diff` and `smurf stf plan`
"""

pages = {}


TYPE = "@type"  # of a schema.org object


def markdown_name(page):
    return "index.md" if page.is_homepage else page.url.strip("/") + ".md"


def first_paragraph(markdown):
    """The first plain paragraph, as a description of at most 160 characters."""
    text = re.sub(r"```.*?```", "", markdown, flags=re.S)
    for block in re.split(r"\n\s*\n", text):
        block = " ".join(block.split())
        if not block or re.match(r"[#<!|>\-*=`:]", block):
            continue
        block = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", block)
        block = re.sub(r"[`*]", "", block)
        if len(block) > 160:
            block = block[:157].rsplit(" ", 1)[0].rstrip(",.;:") + "..."
        return block
    return ""


def on_page_markdown(markdown, page, config, files):
    if not page.meta.get("description"):
        text = first_paragraph(markdown)
        if page.url.startswith("cli/"):
            # These pages are generated and start with "## smurf stf plan".
            command = re.match(r"#+ (.+)", markdown.lstrip())
            if command:
                page.meta.setdefault("title", command[1])
                text = f"{command[1]}: {text}"
        page.meta["description"] = text or config.site_description
    pages[page.file.src_uri] = (page, markdown)
    return markdown


def on_page_context(context, page, config, nav):
    page.meta["markdown_url"] = config.site_url + markdown_name(page)
    if page.is_homepage:
        data = {
            "@context": "https://schema.org",
            TYPE: "SoftwareApplication",
            "name": "Smurf",
            "description": page.meta["description"],
            "url": config.site_url,
            "applicationCategory": "DeveloperApplication",
            "operatingSystem": "macOS, Linux, Windows",
            "offers": {TYPE: "Offer", "price": "0", "priceCurrency": "USD"},
            "sameAs": config.repo_url,
            "author": {TYPE: "Organization", "name": "CloudDrove", "url": "https://clouddrove.com"},
        }
    else:
        data = {
            "@context": "https://schema.org",
            TYPE: "TechArticle",
            "headline": page.meta.get("title") or page.title,
            "description": page.meta["description"],
            "url": page.canonical_url,
            "isPartOf": {TYPE: "WebSite", "name": "Smurf", "url": config.site_url},
        }
    # "<" could end the script element early.
    page.meta["json_ld"] = json.dumps(data).replace("<", "\\u003c")
    return context


def on_post_build(config):
    site = Path(config.site_dir)
    base = config.site_url
    for page, markdown in pages.values():
        target = site / markdown_name(page)
        target.parent.mkdir(parents=True, exist_ok=True)
        # Relative links in the source are written for the source folder.
        target.write_text(f"<!-- {page.canonical_url} -->\n\n{markdown.strip()}\n", encoding="utf-8")

    def line(page):
        title = page.meta.get("title") or page.title
        return f"- [{title}]({base}{markdown_name(page)}): {page.meta['description']}"

    everything = [p for p, _ in pages.values()]
    guides = [p for p in everything if not p.url.startswith("cli/")]
    commands = sorted((p for p in everything if p.url.startswith("cli/")), key=lambda p: p.url)
    head = f"# Smurf\n\n> {ABOUT}\n\n{FACTS}"
    (site / "llms.txt").write_text(
        f"{head}\n## Guides\n\n" + "\n".join(map(line, guides))
        + "\n\n## Optional\n\n"
        + f"- [All guides in one file]({base}llms-full.txt)\n"
        + "\n".join(map(line, commands)) + "\n",
        encoding="utf-8",
    )
    (site / "llms-full.txt").write_text(
        head + "".join(
            f"\n\n---\nSource: {p.canonical_url}\n\n{m.strip()}\n"
            for p, m in pages.values() if p in guides and p.file.src_uri != "changelog.md"
        ),
        encoding="utf-8",
    )
