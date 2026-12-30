# Installs tuimessenger on Windows from its GitHub releases, in PowerShell:
#   irm https://raw.githubusercontent.com/whyyor/tuimessenger/main/install.ps1 | iex
# $env:TUIMESSENGER_VERSION = 'v0.1.0' picks a release (default: the latest); $env:TUIMESSENGER_INSTALL_DIR where
# tuimessenger.exe goes (default: %LOCALAPPDATA%\Programs\tuimessenger). No admin. Run it again to update; delete the
# folder to uninstall.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue' # Invoke-WebRequest's progress bar makes downloads much slower in 5.1
# Windows PowerShell 5.1 may still default to TLS 1.0, which GitHub refuses.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$repo = 'whyyor/tuimessenger'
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

# The latest release's files are under releases/latest/download: no API call, so no rate limit. Its checksums name
# the Windows zip, and that name carries the version.
$tag = $env:TUIMESSENGER_VERSION
$base = if ($tag) { "https://github.com/$repo/releases/download/$tag" } else { "https://github.com/$repo/releases/latest/download" }

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("tuimessenger-install-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
	try {
		Invoke-WebRequest -UseBasicParsing "$base/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt')
	} catch {
		Fail "couldn't download $base/checksums.txt ($($_.Exception.Message))"
	}
	$line = Get-Content (Join-Path $tmp 'checksums.txt') |
		Where-Object { $_ -match '^([0-9a-fA-F]{64})\s+\*?(tuimessenger_(v[0-9A-Za-z.+-]+)_windows_amd64)\.zip$' } |
		Select-Object -First 1
	if (-not $line) { Fail "this release has no Windows build" }
	$null = $line -match '^([0-9a-fA-F]{64})\s+\*?(tuimessenger_(v[0-9A-Za-z.+-]+)_windows_amd64)\.zip$'
	$want, $name = $Matches[1].ToLower(), $Matches[2]
	if ($tag -and $Matches[3] -ne $tag) { Fail "the $tag checksums are for $($Matches[3])" }
	$tag = $Matches[3]

	Write-Host "Downloading tuimessenger $tag for Windows..."
	try {
		Invoke-WebRequest -UseBasicParsing "$base/$name.zip" -OutFile (Join-Path $tmp "$name.zip")
	} catch {
		Fail "couldn't download $name.zip ($($_.Exception.Message))"
	}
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

# On the user's PATH (not the machine's: no admin), for new terminals; and in this one. Read and written raw in the
# registry: [Environment] would expand entries like %USERPROFILE%\bin and store them expanded for good.
$envKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
try {
	$userPath = $envKey.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
	$parts = @($userPath -split ';' | Where-Object { $_ })
	if ($parts -notcontains $dir) {
		$envKey.SetValue('Path', (($parts + $dir) -join ';'), [Microsoft.Win32.RegistryValueKind]::ExpandString)
		# Setting a variable through [Environment] tells running programs (Explorer) that the environment changed.
		[Environment]::SetEnvironmentVariable('TUIMESSENGER_INSTALLING', '1', 'User')
		[Environment]::SetEnvironmentVariable('TUIMESSENGER_INSTALLING', $null, 'User')
		Write-Host "Added $dir to your PATH (new terminals will have it)."
	}
} finally {
	$envKey.Close()
}
if (($env:Path -split ';') -notcontains $dir) { $env:Path = "$env:Path;$dir" }

& $exe version
Write-Host ""
Write-Host "Installed. Start it with: tuimessenger tui"
Write-Host "Windows support is experimental. Problems? https://github.com/$repo/issues"
Write-Host "Windows Terminal and a Nerd Font are recommended; the old console window works but looks plainer."
