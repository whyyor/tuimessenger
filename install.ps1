# Installs tuimessenger on Windows from its GitHub releases, in PowerShell:
#   irm https://raw.githubusercontent.com/whyyor/tuimessenger/main/install.ps1 | iex
# $env:TUIMESSENGER_VERSION = 'v0.1.0' picks a release (default: the latest); $env:TUIMESSENGER_INSTALL_DIR where
# tuimessenger.exe goes (default: %LOCALAPPDATA%\Programs\tuimessenger); $env:TUIMESSENGER_REPO installs from a fork
# (default: whyyor/tuimessenger). No admin. Run it again to update; delete the folder to uninstall.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue' # Invoke-WebRequest's progress bar makes downloads much slower in 5.1
# Windows PowerShell 5.1 may still default to TLS 1.0, which GitHub refuses.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$repo = if ($env:TUIMESSENGER_REPO) { $env:TUIMESSENGER_REPO } else { 'whyyor/tuimessenger' }
$dir = if ($env:TUIMESSENGER_INSTALL_DIR) { $env:TUIMESSENGER_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\tuimessenger' }

function Fail($msg) {
	Write-Host "tuimessenger install: $msg" -ForegroundColor Red
	throw "tuimessenger install failed"
}

# x64 builds only; Windows 11 on ARM runs them through its x64 emulation.
$arch = $env:PROCESSOR_ARCHITECTURE
if ($env:PROCESSOR_ARCHITEW6432) { $arch = $env:PROCESSOR_ARCHITEW6432 }
if ($arch -ne 'AMD64' -and $arch -ne 'ARM64') {
	Fail "no build for $arch CPUs; see https://github.com/$repo#building"
}

$tag = $env:TUIMESSENGER_VERSION
if (-not $tag) {
	try {
		$tag = (Invoke-RestMethod -UseBasicParsing "https://api.github.com/repos/$repo/releases/latest").tag_name
	} catch {
		Fail "couldn't find the latest release of $repo ($($_.Exception.Message))"
	}
}
$name = "tuimessenger_${tag}_windows_amd64"
$base = "https://github.com/$repo/releases/download/$tag"

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("tuimessenger-install-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
	Write-Host "Downloading tuimessenger $tag for Windows..."
	try {
		Invoke-WebRequest -UseBasicParsing "$base/$name.zip" -OutFile (Join-Path $tmp "$name.zip")
		Invoke-WebRequest -UseBasicParsing "$base/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt')
	} catch {
		Fail "$tag has no Windows build in $repo ($($_.Exception.Message))"
	}

	$line = Get-Content (Join-Path $tmp 'checksums.txt') | Where-Object { $_ -match "\s$([regex]::Escape("$name.zip"))$" }
	if (-not $line) { Fail "no checksum for $name.zip" }
	$want = ($line -split '\s+')[0].ToLower()
	$got = (Get-FileHash -Algorithm SHA256 (Join-Path $tmp "$name.zip")).Hash.ToLower()
	if ($got -ne $want) { Fail "checksum mismatch for $name.zip (got $got, want $want)" }

	Expand-Archive -Path (Join-Path $tmp "$name.zip") -DestinationPath $tmp -Force
	New-Item -ItemType Directory -Path $dir -Force | Out-Null
	$exe = Join-Path $dir 'tuimessenger.exe'
	try {
		Copy-Item -Path (Join-Path $tmp "$name\tuimessenger.exe") -Destination $exe -Force
	} catch {
		Fail "couldn't replace $exe; quit tuimessenger and run this again"
	}
} finally {
	Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}

# On the user's PATH (not the machine's: no admin), for new terminals; and in this one.
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$parts = @($userPath -split ';' | Where-Object { $_ })
if ($parts -notcontains $dir) {
	[Environment]::SetEnvironmentVariable('Path', (($parts + $dir) -join ';'), 'User')
	Write-Host "Added $dir to your PATH (new terminals will have it)."
}
if (($env:Path -split ';') -notcontains $dir) { $env:Path = "$env:Path;$dir" }

& $exe version
Write-Host ""
Write-Host "Installed. Start it with: tuimessenger tui"
Write-Host "Windows Terminal and a Nerd Font are recommended; the old console window works but looks plainer."
