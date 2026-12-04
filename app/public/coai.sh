#!/bin/sh
# One-click setup: use this site's models from Claude Code, Codex, Gemini CLI
# and Antigravity when your own subscription runs out. It adds four commands,
# claude-coai, codex-coai, gemini-coai and agy-coai; the plain claude, codex,
# gemini and agy keep using your own sign-in. Nothing else is changed.
#
#   curl -fsSL https://SITE/coai.sh | sh -s -- <your sk- key> https://SITE
#   curl -fsSL https://SITE/coai.sh | sh -s -- remove
#
# Files: ~/.coai/env (site address and key, readable only by you), the four
# commands (in ~/.local/bin, ~/bin, next to the tools, or ~/.coai/bin), and
# ~/.gemini-coai (Gemini CLI's settings for this site).
set -u

KEY="${1:-}"
URL="${2:-}"
URL="${URL%/}"
DIR="$HOME/.coai"
TOOLS="claude codex gemini agy"

say() { printf '%s\n' "$*"; }
on_path() { case ":$PATH:" in *":$1:"*) return 0 ;; esac; return 1; }

# the PATH line for ~/.coai/bin, when no folder on PATH can take the commands
RC_MARK='# coai: claude-coai, codex-coai, gemini-coai, agy-coai'
RC_LINE='export PATH="$HOME/.coai/bin:$PATH"'

drop_rc_lines() {
	for rc in "$HOME/.zshrc" "$HOME/.bashrc" "$HOME/.bash_profile" "$HOME/.profile"; do
		[ -f "$rc" ] && grep -qs '\.coai/bin' "$rc" || continue
		grep -v -e '\.coai/bin' -e "^$RC_MARK\$" "$rc" >"$rc.coai-tmp" && cat "$rc.coai-tmp" >"$rc"
		rm -f "$rc.coai-tmp"
	done
}

remove() {
	if [ -f "$DIR/bin_dir" ]; then
		bin=$(cat "$DIR/bin_dir")
		for t in $TOOLS; do
			f="$bin/$t-coai"
			grep -qs 'coai.sh' "$f" && rm -f "$f"
		done
	fi
	drop_rc_lines
	rm -rf "$DIR" "$HOME/.gemini-coai"
	say "已卸载：claude-coai、codex-coai、gemini-coai、agy-coai 都删掉了，原来的命令和登录没有变。"
}

if [ "$KEY" = "remove" ]; then
	remove
	exit 0
fi

case "$KEY" in
sk-*) ;;
*)
	say "缺少 Key：请在网站的「API」页复制一键安装命令（里面带着你的 sk- 开头的 Key）。"
	exit 1
	;;
esac
case "$KEY" in *[!A-Za-z0-9_-]*)
	say "Key 的格式不对，请重新复制一键安装命令。"
	exit 1
	;;
esac
case "$URL" in
http://* | https://*) ;;
*)
	say "缺少网站地址，请重新复制一键安装命令。"
	exit 1
	;;
esac
case "$URL" in *[!A-Za-z0-9.:/_-]*)
	say "网站地址的格式不对，请重新复制一键安装命令。"
	exit 1
	;;
esac

FOUND=""
for t in $TOOLS; do
	command -v "$t" >/dev/null 2>&1 && FOUND="$FOUND $t"
done

# where the commands go: a folder on PATH so they work right away (in this
# terminal too), else ~/.coai/bin plus a PATH line in the shell's startup file
BIN=""
for d in "$HOME/.local/bin" "$HOME/bin"; do
	if on_path "$d" && [ -d "$d" ] && [ -w "$d" ]; then
		BIN="$d"
		break
	fi
done
if [ -z "$BIN" ]; then
	for t in $FOUND; do
		d=$(dirname "$(command -v "$t")")
		if [ -d "$d" ] && [ -w "$d" ]; then
			BIN="$d"
			break
		fi
	done
fi
REOPEN=""
if [ -z "$BIN" ]; then
	BIN="$DIR/bin"
	REOPEN=1
fi

mkdir -p "$DIR" "$BIN" "$HOME/.gemini-coai/.gemini" || exit 1

# a command left in another folder by an earlier install
if [ -f "$DIR/bin_dir" ] && [ "$(cat "$DIR/bin_dir")" != "$BIN" ]; then
	old=$(cat "$DIR/bin_dir")
	for t in $TOOLS; do grep -qs 'coai.sh' "$old/$t-coai" && rm -f "$old/$t-coai"; done
fi

# the key, readable only by you
(
	umask 077
	printf "COAI_URL='%s'\nCOAI_KEY='%s'\n" "$URL" "$KEY" >"$DIR/env"
) || exit 1
chmod 600 "$DIR/env"
printf '%s\n' "$BIN" >"$DIR/bin_dir"

write_cmd() {
	# $1 name, then the body
	f="$BIN/$1"
	shift
	if [ -e "$f" ] && ! grep -qs 'coai.sh' "$f"; then
		say "跳过 $(basename "$f")：那里已经有一个同名的文件，不是本脚本装的。"
		return
	fi
	{
		printf '#!/bin/sh\n# made by coai.sh: uses %s for this launch only; your own sign-in is untouched\n. "$HOME/.coai/env"\n' "$URL"
		printf '%s\n' "$@"
	} >"$f" && chmod 755 "$f"
}

write_cmd claude-coai \
	'export ANTHROPIC_BASE_URL="$COAI_URL" ANTHROPIC_AUTH_TOKEN="$COAI_KEY"' \
	'exec claude --model claude-sonnet-5-5 "$@"'
write_cmd codex-coai \
	'export COAI_API_KEY="$COAI_KEY"' \
	'exec codex -c model_providers.coai.name=CoAI -c "model_providers.coai.base_url=$COAI_URL/v1" -c model_providers.coai.env_key=COAI_API_KEY -c model_providers.coai.wire_api=responses -c model_provider=coai -c model=gpt-6.2-sol "$@"'
write_cmd gemini-coai \
	'export GEMINI_CLI_HOME="$HOME/.gemini-coai" GEMINI_API_KEY="$COAI_KEY" GOOGLE_GEMINI_BASE_URL="$COAI_URL"' \
	'exec gemini "$@"'
write_cmd agy-coai \
	'export AGY_LLM_GATEWAY_URL="$COAI_URL" AGY_LLM_GATEWAY_API_KEY="$COAI_KEY" AGY_LLM_GATEWAY_WIRE_PROTOCOL=openai' \
	'exec agy --model claude-sonnet-5-5 "$@"'

# Gemini CLI: API-key sign-in, a default model of this site, and its
# background helpers (summaries, edit fixes, web fetch) on gemini-3.8-flash.
# A settings file you already have (with your MCP servers) is kept.
GS="$HOME/.gemini-coai/.gemini/settings.json"
if ! { grep -qs 'gemini-api-key' "$GS" && grep -qs '"name"' "$GS"; }; then
	[ -f "$GS" ] && cp "$GS" "$GS.bak"
	printf '%s\n' '{"security":{"auth":{"selectedType":"gemini-api-key"}},"model":{"name":"gemini-4-hydrogen"},"modelConfigs":{"customOverrides":[{"match":{"model":"gemini-3-flash-preview"},"modelConfig":{"model":"gemini-3.8-flash"}},{"match":{"model":"gemini-3-pro-preview"},"modelConfig":{"model":"gemini-3.8-flash"}},{"match":{"model":"flash-lite"},"modelConfig":{"model":"gemini-3.8-flash"}}]}}' >"$GS"
fi
# the gemini-coai alias of the 19.109 setup would hide the new command
[ -f "$HOME/.gemini-coai/alias.sh" ] && printf '%s\n' '# replaced by coai.sh: gemini-coai is a command now' >"$HOME/.gemini-coai/alias.sh"

if [ -n "$REOPEN" ]; then
	drop_rc_lines
	added=""
	for rc in "$HOME/.zshrc" "$HOME/.bashrc" "$HOME/.bash_profile"; do
		if [ -f "$rc" ]; then
			printf '\n%s\n%s\n' "$RC_MARK" "$RC_LINE" >>"$rc"
			added=1
		fi
	done
	if [ -z "$added" ]; then
		case "${SHELL:-}" in
		*/zsh) rc="$HOME/.zshrc" ;;
		*) rc="$HOME/.bashrc" ;;
		esac
		printf '%s\n%s\n' "$RC_MARK" "$RC_LINE" >>"$rc"
	fi
else
	drop_rc_lines
fi

say ""
say "装好了。订阅额度用完时，在原来的命令后面加 -coai，就用本站的模型："
for t in $TOOLS; do
	case $t in
	claude) name="Claude Code" ;;
	codex) name="Codex" ;;
	gemini) name="Gemini CLI" ;;
	agy) name="Antigravity" ;;
	esac
	case " $FOUND " in
	*" $t "*) say "  $t-coai" ;;
	*) say "  $t-coai（这台电脑上还没装 $name，装好后就能用）" ;;
	esac
done
say "Claude Code 用完额度时：输入 /exit 退出，再输入 claude-coai -c 接着刚才的对话。"
say "平时照常输入原来的命令，还是用你自己的订阅。"
if [ -n "$REOPEN" ]; then
	say ""
	say "请关掉这个终端窗口，重新打开一个，新命令才能用。"
fi
