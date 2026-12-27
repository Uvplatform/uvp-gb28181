#Requires -Version 5.1
#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [string]$BackendAccount = '',
    [switch]$Uninstall
)
$ErrorActionPreference = 'Stop'
$name = 'UVPSIPFirewall'
$dir = Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'UVPSIPFirewall'
$exe = Join-Path $dir 'uvp-firewall-agent.exe'
$source = Join-Path $PSScriptRoot 'bin\uvp-firewall-agent.exe'
$sc = Join-Path $env:SystemRoot 'System32\sc.exe'
$existing = Get-CimInstance Win32_Service -Filter "Name='$name'"
if ($existing -and !$existing.PathName.StartsWith(('"' + $exe + '" --user-sid '), [StringComparison]::OrdinalIgnoreCase)) {
    throw '存在其他同名服务，已取消操作。'
}
if ((Test-Path -LiteralPath $dir) -and ((Get-Item -LiteralPath $dir).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
    throw '服务目录不能是链接。'
}
if ($Uninstall) {
    if (!$existing) { throw '未找到 UVP 防火墙服务。' }
    Stop-Service -Name $name
    & $exe --cleanup
    if ($LASTEXITCODE -ne 0) { throw '未能清理 UVP 规则，请检查 Windows 防火墙服务。' }
    & $sc delete $name
    if ($LASTEXITCODE -ne 0) { throw '删除服务失败。' }
    Remove-Item -LiteralPath $exe
    if (!(Get-ChildItem -LiteralPath $dir -Force)) { Remove-Item -LiteralPath $dir }
    Write-Host '已移除 UVP 防火墙服务及其专用规则。'
    exit
}
if (!(Test-Path -LiteralPath $source -PathType Leaf)) { throw "找不到 $source" }
if ($BackendAccount) {
    $sid = ([Security.Principal.NTAccount]$BackendAccount).Translate([Security.Principal.SecurityIdentifier]).Value
} elseif ($existing -and $existing.PathName -match ' --user-sid (S-1-[0-9-]+)$') {
    $sid = $Matches[1]
} else {
    $sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
}
if ($sid -notmatch '^S-1-5-21-\d+-\d+-\d+-\d+$' -and $sid -ne 'S-1-5-18') { throw '请指定运行 UVP 后端的本机或域用户。' }
$command = '"' + $exe + '" --user-sid ' + $sid
if (!$existing -and (Test-Path -LiteralPath $dir)) { throw "已有服务目录，请先检查 $dir" }
if (!$existing) { New-Item -Type Directory -Path $dir | Out-Null }
# The privileged service must never run binaries from the writable green package.
& "$env:SystemRoot\System32\icacls.exe" $dir /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' | Out-Null
if ($LASTEXITCODE -ne 0) { throw '无法设置服务目录权限。' }
if ($existing) { Stop-Service -Name $name }
Copy-Item -LiteralPath $source -Destination $exe -Force
if (!$existing) {
    New-Service -Name $name -DisplayName 'UVP SIP Firewall' -BinaryPathName $command -StartupType Automatic -DependsOn MpsSvc | Out-Null
} elseif ($existing.PathName -ne $command) {
    $result = Invoke-CimMethod -InputObject $existing -MethodName Change -Arguments @{ PathName = $command }
    if ($result.ReturnValue -ne 0) { throw '更新后端账号失败。' }
}
& $sc failure $name reset= 86400 actions= restart/5000/restart/15000/restart/60000
if ($LASTEXITCODE -ne 0) { throw '无法设置服务恢复策略。' }
Start-Service -Name $name
Write-Host "防火墙代理已启动，授权后端用户 SID 为 $sid。请在国标接入安全页面核对联动状态。"
