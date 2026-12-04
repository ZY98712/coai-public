#!/usr/bin/env python3
"""Fix the shortcut choices in the Windows installer that Tauri 1.5 generates.

Tauri's NSIS script asks twice: the Start menu page has a box "do not
create shortcuts" (it only covers the Start menu), and the last page has
"create desktop shortcut" ticked no matter what was chosen before. A user
who said "no shortcuts" found the desktop box ticked again.

This script, run on the generated installer.nsi before makensis:
  1. names the Start menu box for what it does ("不在开始菜单创建快捷方式");
  2. starts the desktop box unticked when the user ticked that box, so the
     earlier "no" carries over (the user can still tick it).

Usage: patch_nsis.py <dir with installer.nsi> [more .nsi files...]
Safe to run twice. Keeps the file's encoding (Tauri writes UTF-16 LE).
"""
import sys
from pathlib import Path

MARK = "; CoAI shortcut choices"

STARTMENU = "!insertmacro MUI_PAGE_STARTMENU Application $AppStartMenuFolder"
FINISH = "!insertmacro MUI_PAGE_FINISH"

TAIL = r"""
; CoAI shortcut choices: on the last page the desktop shortcut box starts
; unticked when the user ticked "no Start menu shortcut" (MUI keeps a ">" in
; front of the folder name then), so an earlier "no" is not undone.
Function CoaiFinishPageShow
  StrCpy $R9 $AppStartMenuFolder 1
  ${If} $R9 == ">"
    SendMessage $mui.FinishPage.ShowReadme ${BM_SETCHECK} ${BST_UNCHECKED} 0
  ${EndIf}
FunctionEnd

LangString noStartMenuShortcut ${LANG_SIMPCHINESE} "不在开始菜单创建快捷方式(&N)"
LangString noStartMenuShortcut ${LANG_ENGLISH} "&Do not create a Start menu shortcut"
"""


def read(path: Path) -> tuple[str, str]:
    raw = path.read_bytes()
    if raw.startswith(b"\xff\xfe") or raw.startswith(b"\xfe\xff"):
        return raw.decode("utf-16"), "utf-16"
    if raw.startswith(b"\xef\xbb\xbf"):
        return raw.decode("utf-8-sig"), "utf-8-sig"
    return raw.decode("utf-8"), "utf-8"


def patch(path: Path) -> str:
    text, encoding = read(path)
    if MARK in text:
        return "already patched"
    newline = "\r\n" if "\r\n" in text else "\n"

    if text.count(STARTMENU) != 1 or text.count(FINISH) != 1:
        raise SystemExit(f"{path}: unexpected script layout, not patched")

    text = text.replace(
        STARTMENU,
        '!define MUI_STARTMENUPAGE_TEXT_CHECKBOX "$(noStartMenuShortcut)"'
        + newline
        + STARTMENU,
    )
    text = text.replace(
        FINISH,
        "!define MUI_PAGE_CUSTOMFUNCTION_SHOW CoaiFinishPageShow" + newline + FINISH,
    )
    text = text.rstrip() + newline + TAIL.replace("\n", newline)
    path.write_bytes(text.encode(encoding))
    return "patched"


def main() -> None:
    if len(sys.argv) < 2:
        raise SystemExit(__doc__)
    for arg in sys.argv[1:]:
        target = Path(arg)
        files = [target / "installer.nsi"] if target.is_dir() else [target]
        for file in files:
            print(f"{file}: {patch(file)}")


if __name__ == "__main__":
    main()
