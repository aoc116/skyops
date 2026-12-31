package hardening

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
)

type WindowsRDPOptions struct {
	JobID int64

	OriginalPort int
	TargetPort   int

	AllowedCIDRs []string

	Username string

	ChangePassword bool
	Password       string

	WatchdogSeconds int

	PlatformSourceIP string
}

type WindowsRDPPlan struct {
	Script     []byte
	Payload    []byte
	ScriptHash string
}

type WindowsRDPPayload struct {
	JobID int64 `json:"job_id"`

	OriginalPort int `json:"original_port"`
	TargetPort   int `json:"target_port"`

	AllowedCIDRs []string `json:"allowed_cidrs"`

	Username string `json:"username"`

	ChangePassword bool `json:"change_password"`

	Password string `json:"password"`

	WatchdogSeconds int `json:"watchdog_seconds"`

	PlatformSourceIP string `json:"platform_source_ip"`
}

func ValidateRDPPort(port int) error {
	if port < 1024 || port > 65535 {
		return errors.New("RDP port must be between 1024 and 65535")
	}

	return nil
}

func ValidateWindowsAccount(username string) error {
	username = strings.TrimSpace(username)

	if username == "" || len(username) > 128 {
		return errors.New("invalid Windows account")
	}

	if strings.ContainsAny(
		username,
		"\r\n\t/\\\"'`$;&|<>",
	) {
		return errors.New("unsafe Windows account name")
	}

	return nil
}

func BuildWindowsRDPPlan(
	options WindowsRDPOptions,
) (*WindowsRDPPlan, error) {
	if options.JobID <= 0 {
		return nil, errors.New("invalid hardening job ID")
	}

	if err := ValidateRDPPort(options.TargetPort); err != nil {
		return nil, err
	}

	if options.OriginalPort < 1 ||
		options.OriginalPort > 65535 {
		return nil, errors.New("invalid original RDP port")
	}

	if options.OriginalPort == options.TargetPort {
		return nil, errors.New("target RDP port must differ from original port")
	}

	if err := ValidateWindowsAccount(options.Username); err != nil {
		return nil, err
	}

	if options.WatchdogSeconds == 0 {
		options.WatchdogSeconds = 240
	}

	if options.WatchdogSeconds < 60 ||
		options.WatchdogSeconds > 900 {
		return nil, errors.New("invalid watchdog timeout")
	}

	cidrs, err := ValidateCIDRs(
		options.AllowedCIDRs,
		options.PlatformSourceIP,
	)

	if err != nil {
		return nil, err
	}

	if options.ChangePassword {
		if err := ValidatePassword(
			options.Password,
			16,
			true,
			true,
			true,
			true,
		); err != nil {
			return nil, err
		}
	}

	payload := WindowsRDPPayload{
		JobID:            options.JobID,
		OriginalPort:     options.OriginalPort,
		TargetPort:       options.TargetPort,
		AllowedCIDRs:     cidrs,
		Username:         options.Username,
		ChangePassword:   options.ChangePassword,
		Password:         options.Password,
		WatchdogSeconds:  options.WatchdogSeconds,
		PlatformSourceIP: options.PlatformSourceIP,
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	script := []byte(windowsRDPPS1)

	return &WindowsRDPPlan{
		Script:     script,
		Payload:    []byte(base64.StdEncoding.EncodeToString(encoded)),
		ScriptHash: fmt.Sprintf("%x", sha256Sum(script)),
	}, nil
}

func ValidateWindowsProbeAddress(
	host string,
	port int,
) error {
	if strings.TrimSpace(host) == "" ||
		strings.ContainsAny(host, "\r\n\t /\\@") {
		return errors.New("invalid Windows host")
	}

	if err := ValidateRDPPort(port); err != nil {
		return err
	}

	return nil
}

func ValidateWindowsCIDRs(
	values []string,
	source string,
) ([]string, error) {
	if net.ParseIP(source) == nil {
		return nil, ErrWhitelistMissingSource
	}

	sourceIP, err := netip.ParseAddr(source)
	if err != nil {
		return nil, ErrWhitelistMissingSource
	}

	result, err := ValidateCIDRs(values, source)
	if err != nil {
		return nil, err
	}

	for _, value := range result {
		prefix, parseErr := netip.ParsePrefix(value)

		if parseErr == nil && prefix.Contains(sourceIP) {
			return result, nil
		}
	}

	return nil, ErrWhitelistMissingSource
}

func BuildWindowsControlScript(
	jobID int64,
	action string,
) (string, error) {
	if jobID <= 0 {
		return "", errors.New("invalid hardening job ID")
	}

	if action != "Confirm" && action != "Rollback" {
		return "", errors.New("invalid Windows hardening action")
	}

	return fmt.Sprintf(
		`& "$env:ProgramData\Xiagaoxiagmu\Hardening\%d\control.ps1" -Action %s`,
		jobID,
		action,
	), nil
}

const windowsRDPPS1 = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$Base = Join-Path $env:ProgramData 'Xiagaoxiagmu\Hardening'
$TaskPrefix = 'Xiagaoxiagmu-Hardening-'
$FirewallPrefix = 'Xiagaoxiagmu-RDP-'

function Write-Result {
    param([string]$Message)
    Write-Output $Message
}

function Test-Administrator {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole(
        [Security.Principal.WindowsBuiltInRole]::Administrator
    )
}

if (-not (Test-Administrator)) {
    throw 'Administrator privilege required'
}

if (-not (Test-Path $Base)) {
    New-Item -Path $Base -ItemType Directory -Force | Out-Null
}

$PayloadLine = [Console]::In.ReadLine()

if ([string]::IsNullOrWhiteSpace($PayloadLine) -and -not [string]::IsNullOrWhiteSpace($EmbeddedPayload)) {
    $PayloadLine = $EmbeddedPayload
}

if ([string]::IsNullOrWhiteSpace($PayloadLine)) {
    throw 'Missing hardening payload'
}

$PayloadBytes = [Convert]::FromBase64String($PayloadLine)
$PayloadText = [Text.Encoding]::UTF8.GetString($PayloadBytes)
$Config = $PayloadText | ConvertFrom-Json

$JobID = [long]$Config.job_id
$OldPort = [int]$Config.original_port
$NewPort = [int]$Config.target_port
$Timeout = [int]$Config.watchdog_seconds
$Username = [string]$Config.username
$Password = [string]$Config.password
$ChangePassword = [bool]$Config.change_password

if ($NewPort -lt 1024 -or $NewPort -gt 65535) {
    throw 'Invalid target RDP port'
}

if ($OldPort -lt 1 -or $OldPort -gt 65535) {
    throw 'Invalid original RDP port'
}

if ($NewPort -eq $OldPort) {
    throw 'Target RDP port must differ from original port'
}

if ($Timeout -lt 60 -or $Timeout -gt 900) {
    throw 'Invalid watchdog timeout'
}

if ($Username -notmatch '^[A-Za-z0-9_.@-]{1,128}$') {
    throw 'Invalid local account name'
}

$JobDir = Join-Path $Base ([string]$JobID)

if (Test-Path $JobDir) {
    throw 'Hardening job already exists'
}

New-Item -Path $JobDir -ItemType Directory -Force | Out-Null

$StateFile = Join-Path $JobDir 'state.json'
$RollbackFile = Join-Path $JobDir 'rollback.ps1'
$ControlFile = Join-Path $JobDir 'control.ps1'
$TaskName = $TaskPrefix + $JobID
$FirewallName = $FirewallPrefix + $JobID

$RegPath = 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp'

$OldRegistryValue = Get-ItemPropertyValue -Path $RegPath -Name PortNumber

if ($OldRegistryValue -ne $OldPort) {
    throw 'Original RDP port changed since planning'
}

$Cidrs = @($Config.allowed_cidrs)

if ($Cidrs.Count -eq 0) {
    throw 'Empty firewall whitelist'
}

$SourceIP = [string]$Config.platform_source_ip
$SourceAddress = [System.Net.IPAddress]::Parse($SourceIP)
$SourceIncluded = $false

foreach ($Cidr in $Cidrs) {
    if ($Cidr -notmatch '^([0-9a-fA-F:.]+)(/[0-9]{1,3})?$') {
        throw 'Invalid CIDR entry'
    }

    $Parts = $Cidr.Split('/')
    $Address = [System.Net.IPAddress]::Parse($Parts[0])

    if ($Parts.Count -eq 2) {
        $Prefix = [int]$Parts[1]
    } elseif ($Address.AddressFamily -eq 'InterNetwork') {
        $Prefix = 32
    } else {
        $Prefix = 128
    }

    $Maximum = if ($Address.AddressFamily -eq 'InterNetwork') { 32 } else { 128 }

    if ($Prefix -lt 0 -or $Prefix -gt $Maximum) {
        throw 'Invalid CIDR prefix'
    }

    if ($Address.AddressFamily -ne $SourceAddress.AddressFamily) {
        continue
    }

    $NetworkBytes = $Address.GetAddressBytes()
    $SourceBytes = $SourceAddress.GetAddressBytes()
    $Remaining = $Prefix
    $Matches = $true

    for ($i = 0; $i -lt $NetworkBytes.Length; $i++) {
        if ($Remaining -ge 8) {
            if ($NetworkBytes[$i] -ne $SourceBytes[$i]) {
                $Matches = $false
                break
            }
            $Remaining -= 8
        } elseif ($Remaining -gt 0) {
            $Mask = (255 -shl (8 - $Remaining)) -band 255
            if (($NetworkBytes[$i] -band $Mask) -ne ($SourceBytes[$i] -band $Mask)) {
                $Matches = $false
                break
            }
            $Remaining = 0
        }
    }

    if ($Matches) {
        $SourceIncluded = $true
    }
}

if (-not $SourceIncluded) {
    throw 'Platform source IP is not included in whitelist'
}

$ExistingListener = Get-NetTCPConnection -State Listen -LocalPort $NewPort -ErrorAction SilentlyContinue

if ($ExistingListener) {
    throw 'Target RDP port is already occupied'
}

$OriginalFirewallRules = @(
    Get-NetFirewallRule -ErrorAction SilentlyContinue |
    Where-Object { $_.DisplayName -eq $FirewallName }
)

if ($OriginalFirewallRules.Count -gt 0) {
    throw 'Hardening firewall rule already exists'
}

$SnapshotRules = @()

Get-NetFirewallRule -ErrorAction SilentlyContinue |
    Where-Object {
        $_.Direction -eq 'Inbound' -and
        $_.Action -eq 'Allow' -and
        $_.Enabled -eq 'True'
    } |
    ForEach-Object {
        $rule = $_
        $ports = @(Get-NetFirewallPortFilter -AssociatedNetFirewallRule $rule -ErrorAction SilentlyContinue)
        foreach ($portFilter in $ports) {
            $localPorts = @($portFilter.LocalPort)
            if ($localPorts -contains [string]$OldPort -or $localPorts -contains [string]$NewPort -or $rule.DisplayName -match 'Remote Desktop|RDP') {
                $SnapshotRules += [pscustomobject]@{
                    Name = $rule.Name
                    DisplayName = $rule.DisplayName
                    Enabled = [string]$rule.Enabled
                    LocalPort = ($localPorts -join ',')
                }
            }
        }
    }

$State = @{
    JobID = $JobID
    OldPort = $OldPort
    NewPort = $NewPort
    FirewallName = $FirewallName
    TaskName = $TaskName
    OriginalFirewallNames = @($SnapshotRules | ForEach-Object { $_.DisplayName })
    FirewallSnapshot = $SnapshotRules
    PasswordChanged = $false
    Confirmed = $false
    CreatedAt = (Get-Date).ToUniversalTime().ToString('o')
}

$State | ConvertTo-Json -Depth 8 | Set-Content -Path $StateFile -Encoding UTF8

$RollbackCode = @'
param([long]$JobID)

$Base = Join-Path $env:ProgramData 'Xiagaoxiagmu\Hardening'
$JobDir = Join-Path $Base ([string]$JobID)
$StateFile = Join-Path $JobDir 'state.json'

if (-not (Test-Path $StateFile)) {
    exit 0
}

$Mutex = New-Object System.Threading.Mutex($false, ('Global\Xiagaoxiagmu-Hardening-' + $JobID))
$Locked = $false
try {
if (-not $Mutex.WaitOne(15000)) {
    throw 'Hardening lock busy'
}
$Locked = $true

$State = Get-Content $StateFile -Raw | ConvertFrom-Json
$RegPath = 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp'

Set-ItemProperty -Path $RegPath -Name PortNumber -Value ([int]$State.OldPort)

Get-NetFirewallRule -DisplayName $State.FirewallName -ErrorAction SilentlyContinue |
    Remove-NetFirewallRule

foreach ($item in @($State.FirewallSnapshot)) {
    if (-not $item) { continue }
    $existing = Get-NetFirewallRule -Name $item.Name -ErrorAction SilentlyContinue
    if ($existing) {
        if ($item.Enabled -eq 'True') {
            Enable-NetFirewallRule -Name $item.Name
        }
    }
}

Restart-Service TermService -Force
Start-Sleep -Seconds 3

$Listener = Get-NetTCPConnection -State Listen -LocalPort ([int]$State.OldPort) -ErrorAction SilentlyContinue

if (-not $Listener) {
    throw 'Original RDP port failed to recover'
}

Unregister-ScheduledTask -TaskName $State.TaskName -Confirm:$false -ErrorAction SilentlyContinue

Remove-Item $JobDir -Recurse -Force
} finally {
    if ($Locked) { $Mutex.ReleaseMutex() }
    $Mutex.Dispose()
}
'@

Set-Content -Path $RollbackFile -Value $RollbackCode -Encoding UTF8

$ControlCode = @'
param(
    [Parameter(Mandatory=$true)]
    [ValidateSet('Confirm','Rollback')]
    [string]$Action
)

# BATCH15_RECEIPT_FUNCTION

$ErrorActionPreference = 'Stop'
$JobDir = $PSScriptRoot
$StateFile = Join-Path $JobDir 'state.json'

if (-not (Test-Path $StateFile)) {
    throw 'Hardening transaction not found'
}

$State = Get-Content $StateFile -Raw | ConvertFrom-Json
$TaskName = [string]$State.TaskName
$Batch15RollbackTaskName = $TaskName
$Batch15RollbackTaskPath = '\'
$Mutex = New-Object System.Threading.Mutex($false, ('Global\Xiagaoxiagmu-Hardening-' + [string]$State.JobID))
$Locked = $false
try {
if (-not $Mutex.WaitOne(15000)) {
    throw 'Hardening lock busy'
}
$Locked = $true

if ($Action -eq 'Confirm') {
    $Listener = Get-NetTCPConnection -State Listen -LocalPort ([int]$State.NewPort) -ErrorAction SilentlyContinue
    if (-not $Listener) {
        throw 'New RDP port is not listening'
    }

    # BATCH15_RECEIPT_CONFIRM

    $State | Add-Member -NotePropertyName Confirmed -NotePropertyValue $true -Force
    $State | ConvertTo-Json -Depth 8 | Set-Content -Path $StateFile -Encoding UTF8

    Write-Output 'CONFIRMED'
    exit 0
}

if ($Action -eq 'Rollback') {
    $RollbackFile = Join-Path $JobDir 'rollback.ps1'
    if (-not (Test-Path $RollbackFile)) {
        throw 'Rollback script is missing'
    }

    & $RollbackFile -JobID ([long]$State.JobID)
    Write-Output 'ROLLED_BACK'
    Write-Output 'PASSWORD_ROLLBACK=NO'
    exit 0
}
} finally {
    if ($Locked) { $Mutex.ReleaseMutex() }
    $Mutex.Dispose()
}
'@

Set-Content -Path $ControlFile -Value $ControlCode -Encoding UTF8

$TaskAction = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument ('-NoProfile -NonInteractive -ExecutionPolicy Bypass -File "' + $RollbackFile + '" -JobID ' + $JobID)
$TaskTrigger = New-ScheduledTaskTrigger -Once -At (Get-Date).AddSeconds($Timeout)
$TaskSettings = New-ScheduledTaskSettingsSet -StartWhenAvailable -ExecutionTimeLimit (New-TimeSpan -Minutes 5)

Register-ScheduledTask -TaskName $TaskName -Action $TaskAction -Trigger $TaskTrigger -Settings $TaskSettings -User 'SYSTEM' -RunLevel Highest -Force | Out-Null

New-NetFirewallRule -DisplayName $FirewallName -Direction Inbound -Protocol TCP -LocalPort $NewPort -RemoteAddress $Cidrs -Action Allow -Profile Any -Enabled True | Out-Null

Set-ItemProperty -Path $RegPath -Name PortNumber -Value $NewPort

Restart-Service TermService -Force
Start-Sleep -Seconds 3

$Listener = Get-NetTCPConnection -State Listen -LocalPort $NewPort -ErrorAction SilentlyContinue

if (-not $Listener) {
    & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $RollbackFile -JobID $JobID
    throw 'Target RDP port did not start listening'
}

if ($ChangePassword) {
    if ($Password.Length -lt 16 -or $Password -match '[:\r\n]') {
        throw 'Invalid replacement password'
    }

    $SecurePassword = ConvertTo-SecureString -String $Password -AsPlainText -Force
    $LocalUser = Get-LocalUser -Name $Username -ErrorAction Stop
    Set-LocalUser -Name $Username -Password $SecurePassword

    $State.PasswordChanged = $true
    $State | ConvertTo-Json -Depth 8 | Set-Content -Path $StateFile -Encoding UTF8

    $Password = $null
    $SecurePassword = $null
}

$PayloadBytes = $null
$PayloadText = $null

Write-Result 'STAGING_READY'
Write-Result ('JOB_ID=' + $JobID)
Write-Result ('OLD_PORT=' + $OldPort)
Write-Result ('NEW_PORT=' + $NewPort)
Write-Result ('WATCHDOG_SECONDS=' + $Timeout)
Write-Result ('PASSWORD_CHANGED=' + $ChangePassword)
Write-Result 'PASSWORD_ROLLBACK=NO'
`
