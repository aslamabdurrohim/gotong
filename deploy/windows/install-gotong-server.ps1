# Runs gotong-server at Windows startup as a scheduled task (restarts if it stops).
# Run in PowerShell as Administrator, from the folder that has gotong-server.exe:
#   powershell -ExecutionPolicy Bypass -File install-gotong-server.ps1 -Addr 100.64.0.1:8787
# Remove: Unregister-ScheduledTask -TaskName GotongServer -Confirm:$false
param(
    [Parameter(Mandatory = $true)][string]$Addr,          # this PC's Tailscale IP + :8787
    [string]$DataDir = "$env:ProgramData\Gotong",
    [string]$TimeZone = "SE Asia Standard Time"            # Windows name for UTC+7 (Jakarta)
)
$ErrorActionPreference = "Stop"
$bin = "$env:ProgramFiles\Gotong"
New-Item -ItemType Directory -Force -Path $bin, $DataDir | Out-Null
Copy-Item -Force .\gotong-server.exe "$bin\gotong-server.exe"
# Only Administrators and SYSTEM may read the data folder (keys, chats).
icacls $DataDir /inheritance:r /grant:r "Administrators:(OI)(CI)F" "SYSTEM:(OI)(CI)F" | Out-Null
Write-Host "Windows uses the PC's own time zone for routines. Current: $((Get-TimeZone).Id). Wanted: $TimeZone"

$action = New-ScheduledTaskAction -Execute "$bin\gotong-server.exe" -Argument "-data `"$DataDir`" -addr $Addr" -WorkingDirectory $DataDir
$trigger = New-ScheduledTaskTrigger -AtStartup
$settings = New-ScheduledTaskSettingsSet -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1) `
    -ExecutionTimeLimit ([TimeSpan]::Zero) -StartWhenAvailable -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
Register-ScheduledTask -TaskName "GotongServer" -Action $action -Trigger $trigger -Settings $settings `
    -User "SYSTEM" -RunLevel Highest -Force | Out-Null
Start-ScheduledTask -TaskName "GotongServer"
Write-Host "Installed. Next, in this Administrator PowerShell:"
Write-Host "  & '$bin\gotong-server.exe' -data '$DataDir' set-key"
Write-Host "  & '$bin\gotong-server.exe' -data '$DataDir' token add macbook"
Write-Host "  Stop-ScheduledTask GotongServer; Start-ScheduledTask GotongServer   (after set-key)"
