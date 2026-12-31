"""Check that every smurf command shown in the docs exists, with its flags.

Run it from the root of the repository, with smurf on the PATH.
"""

import functools
import pathlib
import subprocess
import sys

DOCS = pathlib.Path("docs/sm/docs")
TOP_LEVEL = {"sdkr", "selm", "stf", "deploy", "init", "mcp", "version", "completion"}
END_OF_COMMAND = {"|", ">", "2>/dev/null", "&&", "\\"}


@functools.lru_cache(maxsize=None)
def help_text(command):
    result = subprocess.run(["smurf", *command, "--help"], capture_output=True, text=True, check=False)
    return result.stdout + result.stderr


@functools.lru_cache(maxsize=None)
def subcommands(command):
    _, found, rest = help_text(command).partition("Available Commands:\n")
    if not found:
        return frozenset()
    names = {line.split()[0] for line in rest.split("\n\n")[0].splitlines() if line.strip()}
    return frozenset(names.union(*(aliases((*command, name)) for name in names)))


def aliases(command):
    _, _, rest = help_text(command).partition("Aliases:\n")
    return rest.split("\n")[0].replace(",", " ").split()


@functools.lru_cache(maxsize=None)
def flags(command):
    words = help_text(command).replace(",", " ").replace("=", " ").split()
    return frozenset(word for word in words if word.startswith("-"))


def code_lines(text):
    """Yield the lines inside code blocks, with continued lines joined."""
    inside = False
    for line in text.replace("\\\n", " ").splitlines():
        if line.strip().startswith("```"):
            inside = not inside
        elif inside:
            yield line.split(" #")[0]


def problems(line):
    """Return None if the line runs no smurf command, else what is wrong with it."""
    words = line.replace(";", " ").split()
    if "smurf" not in words:
        return None
    words = words[words.index("smurf") + 1:]
    if not words or words[0] not in TOP_LEVEL or "<command>" in words:
        return None

    command, words = (words[0],), words[1:]
    while words and words[0] in subcommands(command):
        command, words = (*command, words[0]), words[1:]
    if subcommands(command) and words and words[0][0] not in "-[<":
        return [f"unknown command {words[0]}"]

    found = []
    for word in words:
        if word in END_OF_COMMAND:
            break
        flag = word.split("=")[0].strip("'\"[]")
        if flag.startswith("-") and flag not in flags(command):
            found.append(f"{flag} is not a flag of smurf {' '.join(command)}")
    return found


def main():
    checked = failed = 0
    for page in sorted(DOCS.glob("*.md")):
        for line in code_lines(page.read_text(encoding="utf-8")):
            result = problems(line)
            if result is None:
                continue
            checked += 1
            for problem in result:
                failed += 1
                print(f"{page}: {problem}: {line.strip()}")
    print(f"{checked} commands checked, {failed} problems")
    return 1 if failed or not checked else 0


if __name__ == "__main__":
    sys.exit(main())
