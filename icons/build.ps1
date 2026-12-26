# Requires Node.js with sharp and github.com/akavel/rsrc v0.10.2 on PATH.
$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    node export.cjs
    if ($LASTEXITCODE) { throw 'Unable to render LanClip.svg' }
    # Keep the icon first. The tray loads the first resource group (ID 1).
    rsrc -arch amd64 -ico LanClip.ico -o ..\lanclip_windows_amd64.syso
    if ($LASTEXITCODE) { throw 'Resource compilation failed' }
    Copy-Item -LiteralPath LanClip.ico -Destination ../dist/LanClip.ico
} finally { Pop-Location }
