$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    $config = Get-Content -LiteralPath mygo.json -Raw -Encoding UTF8 | ConvertFrom-Json
    $release = $config.version
    if ($release -isnot [string] -or $release -cnotmatch '\A(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\z') {
        throw 'mygo.json version must be major.minor.patch without leading zeros.'
    }
    foreach ($part in $release.Split('.')) {
        if ([int]$part -gt 65535) { throw 'Windows version fields must fit in 16 bits.' }
    }
    $head = Get-Content -LiteralPath CHANGELOG.md -Encoding UTF8 |
        Where-Object { $_ -match '^## \[' } | Select-Object -First 1
    if ($head -cne "## [$release]") { throw 'First release in CHANGELOG.md must match mygo.json.' }

    go mod verify
    if ($LASTEXITCODE) { throw 'Module verification failed' }
    go test ./... -count=1
    if ($LASTEXITCODE) { throw 'Tests failed' }
    go vet ./...
    if ($LASTEXITCODE) { throw 'Static checks failed' }

    $mygo = go list -m -f '{{.Version}}' github.com/egoist/mygo
    if ($LASTEXITCODE) { throw 'Cannot identify MyGo version' }
    go run "github.com/egoist/mygo/cmd/mygo@$mygo" vet .
    if ($LASTEXITCODE) { throw 'MyGo checks failed' }
    go run "github.com/egoist/mygo/cmd/mygo@$mygo" build -platform windows/amd64 -skip-installer
    if ($LASTEXITCODE) { throw 'Build failed' }

    $source = Get-Item -LiteralPath (Join-Path $config.out "windows-amd64/$($config.name).exe")
    $info = $source.VersionInfo
    $numeric = "$($info.FileMajorPart).$($info.FileMinorPart).$($info.FileBuildPart).$($info.FilePrivatePart)"
    if ($info.ProductName -cne $config.name -or $info.FileVersion -cne $release -or
        $info.ProductVersion -cne $release -or $numeric -cne "$release.0") {
        throw 'Windows executable metadata mismatch.'
    }
    $deps = go version -m $source.FullName
    if ($LASTEXITCODE) { throw 'Cannot read Go build metadata.' }
    $notices = Get-Content -LiteralPath docs/THIRD-PARTY.txt -Encoding UTF8
    foreach ($entry in $deps) {
        if ($entry -match '^\s+dep\s+(\S+)\s+(\S+)') {
            $name = "$($Matches[1]) $($Matches[2])"
            if ($notices -cnotcontains $name) { throw "Missing license entry for $name" }
        }
    }

    $dest = New-Item -ItemType Directory -Path dist -Force
    $exe = Join-Path $dest.FullName $source.Name
    Copy-Item -LiteralPath $source.FullName -Destination $exe -Force
    $hash = Get-FileHash -LiteralPath $exe -Algorithm SHA256
    if ($hash.Hash -ne (Get-FileHash -LiteralPath $source.FullName).Hash) {
        throw 'Published file differs from the verified build.'
    }
    Write-Output "$($config.name) $release | $exe"
    Write-Output "SHA256 $($hash.Hash)"
} finally {
    Pop-Location
}
