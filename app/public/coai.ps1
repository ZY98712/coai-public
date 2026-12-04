# One-click setup: use this site's models from Claude Code, Codex, Gemini CLI
# and Antigravity when your own subscription runs out. It adds claude-coai,
# codex-coai, gemini-coai and agy-coai next to the tools it finds; the plain
# claude, codex, gemini and agy keep using your own sign-in. Nothing else is
# changed.
#
#   $k='<your sk- key>'; $u='https://SITE'; irm "$u/coai.ps1" | iex
#   $k='remove'; $u='https://SITE'; irm "$u/coai.ps1" | iex
#
# Files: %USERPROFILE%\.coai\env.cmd (site address and key), the four .cmd
# commands (next to each tool, a folder already on PATH, so no execution
# policy or PATH change is needed), %USERPROFILE%\.gemini-coai (Gemini CLI's
# settings for this site).
& {
	$key = "$k"
	$url = "$u".TrimEnd('/')
	$dir = Join-Path $HOME '.coai'
	$list = Join-Path $dir 'installed.txt'
	$tools = [ordered]@{ claude = 'Claude Code'; codex = 'Codex'; gemini = 'Gemini CLI'; agy = 'Antigravity' }

	function Test-Ours($file) {
		(Test-Path $file) -and (Select-String -Path $file -Pattern 'coai' -SimpleMatch -Quiet)
	}

	if ($key -eq 'remove') {
		if (Test-Path $list) {
			foreach ($f in [IO.File]::ReadAllLines($list)) { if (Test-Ours $f) { Remove-Item $f -Force } }
		}
		foreach ($t in $tools.Keys) {
			$c = Get-Command $t -CommandType Application, ExternalScript -ErrorAction SilentlyContinue | Select-Object -First 1
			if ($c) { $f = Join-Path (Split-Path $c.Source) "$t-coai.cmd"; if (Test-Ours $f) { Remove-Item $f -Force } }
		}
		Remove-Item -Recurse -Force $dir, (Join-Path $HOME '.gemini-coai') -ErrorAction SilentlyContinue
		Write-Host '已卸载：claude-coai、codex-coai、gemini-coai、agy-coai 都删掉了，原来的命令和登录没有变。'
		return
	}
	if ($key -notmatch '^sk-[A-Za-z0-9_-]+$') {
		Write-Host '缺少 Key：请在网站的「API」页复制一键安装命令（里面带着你的 sk- 开头的 Key）。'
		return
	}
	if ($url -notmatch '^https?://[A-Za-z0-9.:/_-]+$') {
		Write-Host '缺少网站地址，请重新复制一键安装命令。'
		return
	}

	New-Item -ItemType Directory -Force $dir, (Join-Path $HOME '.gemini-coai\.gemini') | Out-Null
	[IO.File]::WriteAllText((Join-Path $dir 'env.cmd'), "@set COAI_URL=$url`r`n@set COAI_KEY=$key`r`n")

	$bodies = @{
		claude = "set ANTHROPIC_BASE_URL=%COAI_URL%`r`nset ANTHROPIC_AUTH_TOKEN=%COAI_KEY%`r`nclaude --model claude-sonnet-5-5 %*"
		codex  = "set COAI_API_KEY=%COAI_KEY%`r`ncodex -c model_providers.coai.name=CoAI -c model_providers.coai.base_url=%COAI_URL%/v1 -c model_providers.coai.env_key=COAI_API_KEY -c model_providers.coai.wire_api=responses -c model_provider=coai -c model=gpt-6.2-sol %*"
		gemini = "set GEMINI_CLI_HOME=%USERPROFILE%\.gemini-coai`r`nset GEMINI_API_KEY=%COAI_KEY%`r`nset GOOGLE_GEMINI_BASE_URL=%COAI_URL%`r`ngemini %*"
		agy    = "set AGY_LLM_GATEWAY_URL=%COAI_URL%`r`nset AGY_LLM_GATEWAY_API_KEY=%COAI_KEY%`r`nset AGY_LLM_GATEWAY_WIRE_PROTOCOL=openai`r`nagy --model claude-sonnet-5-5 %*"
	}
	$done = @(); $missing = @(); $paths = @()
	foreach ($t in $tools.Keys) {
		$c = Get-Command $t -CommandType Application, ExternalScript -ErrorAction SilentlyContinue | Select-Object -First 1
		if (-not $c) { $missing += $tools[$t]; continue }
		$f = Join-Path (Split-Path $c.Source) "$t-coai.cmd"
		if ((Test-Path $f) -and -not (Test-Ours $f)) {
			Write-Host "跳过 $t-coai：那里已经有一个同名的文件，不是本脚本装的。"
			continue
		}
		try {
			[IO.File]::WriteAllText($f, "@echo off`r`nrem made by coai.ps1: uses $url for this launch only; your own sign-in is untouched`r`nsetlocal`r`ncall `"%USERPROFILE%\.coai\env.cmd`"`r`n" + $bodies[$t] + "`r`n")
			$done += $t; $paths += $f
		} catch {
			Write-Host "没装好 $t-coai：$($_.Exception.Message)"
		}
	}
	[IO.File]::WriteAllLines($list, [string[]]$paths)

	# Gemini CLI: API-key sign-in, a default model of this site, and its
	# background helpers (summaries, edit fixes, web fetch) on gemini-3.8-flash.
	# A settings file you already have (with your MCP servers) is kept.
	$gs = Join-Path $HOME '.gemini-coai\.gemini\settings.json'
	$keep = (Test-Path $gs) -and (Select-String -Path $gs -Pattern 'gemini-api-key' -SimpleMatch -Quiet) -and (Select-String -Path $gs -Pattern '"name"' -SimpleMatch -Quiet)
	if (-not $keep) {
		if (Test-Path $gs) { Copy-Item $gs "$gs.bak" -Force }
		[IO.File]::WriteAllText($gs, '{"security":{"auth":{"selectedType":"gemini-api-key"}},"model":{"name":"gemini-4-hydrogen"},"modelConfigs":{"customOverrides":[{"match":{"model":"gemini-3-flash-preview"},"modelConfig":{"model":"gemini-3.8-flash"}},{"match":{"model":"gemini-3-pro-preview"},"modelConfig":{"model":"gemini-3.8-flash"}},{"match":{"model":"flash-lite"},"modelConfig":{"model":"gemini-3.8-flash"}}]}}')
	}

	Write-Host ''
	if ($done.Count -eq 0) {
		Write-Host '没找到 Claude Code、Codex、Gemini CLI、Antigravity：先装好其中一个，再运行一次这条命令。'
		return
	}
	Write-Host '装好了。订阅额度用完时，在原来的命令后面加 -coai，就用本站的模型：'
	foreach ($t in $done) { Write-Host "  $t-coai" }
	if ($missing.Count -gt 0) { Write-Host "（这台电脑上还没装 $($missing -join '、')，装好后再运行一次这条命令）" }
	if ($done -contains 'claude') { Write-Host 'Claude Code 用完额度时：输入 /exit 退出，再输入 claude-coai -c 接着刚才的对话。' }
	Write-Host '平时照常输入原来的命令，还是用你自己的订阅。'
}
