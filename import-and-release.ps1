param(
    [Parameter(Mandatory=$true)]
    [string]$ArchivePath,
    [string]$TargetPath = ".\thermalright-wallpaper-engine",
    [string]$Tag = "v0.1.0"
)

$ErrorActionPreference = "Stop"
$Repo = "https://github.com/aehdayb-png/thermalright-wallpaper-engine.git"

if (!(Get-Command git -ErrorAction SilentlyContinue)) {
    throw "Git is required. Install Git for Windows, then run this script again."
}
if (!(Test-Path -LiteralPath $ArchivePath)) {
    throw "Source archive not found: $ArchivePath"
}
$ArchivePath = (Resolve-Path -LiteralPath $ArchivePath).Path

if (Test-Path (Join-Path $TargetPath ".git")) {
    git -C $TargetPath status --short
    if ($LASTEXITCODE -ne 0) { throw "Could not inspect the existing repository." }
    git -C $TargetPath switch main
    if ($LASTEXITCODE -ne 0) { throw "Could not switch to main." }
    git -C $TargetPath pull --ff-only origin main
    if ($LASTEXITCODE -ne 0) { throw "Could not update main. Resolve local changes first." }
} elseif (Test-Path $TargetPath) {
    throw "TargetPath exists but is not a Git repository: $TargetPath"
} else {
    git clone $Repo $TargetPath
    if ($LASTEXITCODE -ne 0) { throw "Git clone failed. Check GitHub sign-in and repository access." }
}

$temp = Join-Path $env:TEMP ("twe-source-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $temp | Out-Null
try {
    Expand-Archive -LiteralPath $ArchivePath -DestinationPath $temp -Force
    $sourceRoot = Join-Path $temp "lcdlite"
    if (!(Test-Path (Join-Path $sourceRoot "main.go")) -or !(Test-Path (Join-Path $sourceRoot "internal\img\atlas.png"))) {
        throw "The archive does not contain the expected complete Go source tree."
    }

    $dest = Join-Path (Resolve-Path $TargetPath).Path "lcdlite"
    if (Test-Path $dest) { Remove-Item -LiteralPath $dest -Recurse -Force }
    Copy-Item -LiteralPath $sourceRoot -Destination $dest -Recurse
    foreach ($name in @("PATCH-NOTES.txt","ROTATION-REFERENCE.txt","PREVIEW-FIX.txt")) {
        $src = Join-Path $temp $name
        if (Test-Path $src) { Copy-Item -LiteralPath $src -Destination (Join-Path $TargetPath $name) -Force }
    }
} finally {
    Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue
}

git -C $TargetPath add -A
if ($LASTEXITCODE -ne 0) { throw "git add failed." }
git -C $TargetPath diff --cached --quiet
if ($LASTEXITCODE -eq 0) {
    Write-Host "No source changes to commit."
} else {
    git -C $TargetPath commit -m "Import complete Go source and panel preview fix"
    if ($LASTEXITCODE -ne 0) { throw "Commit failed. Configure your Git name/email and retry." }
}
git -C $TargetPath push origin main
if ($LASTEXITCODE -ne 0) { throw "Push to main failed. Check GitHub authentication and branch permissions." }

$existing = git -C $TargetPath tag --list $Tag
if ($existing) { throw "Tag $Tag already exists locally. Choose a new -Tag value." }
git -C $TargetPath tag -a $Tag -m "Release $Tag"
if ($LASTEXITCODE -ne 0) { throw "Could not create release tag." }
git -C $TargetPath push origin $Tag
if ($LASTEXITCODE -ne 0) { throw "Tag push failed. The source is on main; check Actions before retrying the tag." }

Write-Host ""
Write-Host "Source pushed. Release build started in GitHub Actions."
Write-Host "When the workflow succeeds, find the EXE here:"
Write-Host "https://github.com/aehdayb-png/thermalright-wallpaper-engine/releases/tag/$Tag"
