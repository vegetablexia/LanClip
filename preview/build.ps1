# Build an offline preview from the same assets used by the Windows and Android apps.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot
$html = Get-Content -LiteralPath "$root/web/index.html" -Raw -Encoding UTF8
$css = Get-Content -LiteralPath "$root/web/style.css" -Raw -Encoding UTF8
$demo = Get-Content -LiteralPath "$PSScriptRoot/demo.js" -Raw -Encoding UTF8
$app = Get-Content -LiteralPath "$root/web/app.js" -Raw -Encoding UTF8
$html = $html.Replace('<link rel="stylesheet" href="style.css">', "<style>$css</style>")
$html = $html.Replace('<script defer src="app.js"></script>', '')
$html = $html.Replace('</body>', "<script>$demo</script><script>$app</script></body>")
New-Item -Path "$root/dist" -ItemType Directory -Force | Out-Null
Set-Content -LiteralPath "$root/dist/LanClip-preview.html" -Encoding UTF8 -Value $html
