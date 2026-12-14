#requires -Version 5.1
[CmdletBinding(PositionalBinding = $false)]
param(
    [Parameter(Mandatory)][string]$ConfigPath,
    [ValidateSet('Check','Apply','Restore')][string]$Action = 'Check',
    [string]$BackupPath
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Assert-Closed {
    if (Get-Process | Where-Object { $_.ProcessName -in 'WeChat','Weixin','WeChatAppEx','WeixinAppEx' }) {
        throw '请先完全退出微信（包括托盘及相关子进程）。'
    }
}

function Read-Config([string]$Path) {
    if ($Path -notmatch '^[A-Za-z]:\\[^:*?\x00-\x1f]+\z' -or ![IO.Path]::GetFullPath($Path).Equals($Path) -or
        [IO.DriveInfo]::new($Path.Substring(0,3)).DriveType -ne 'Fixed') {
        throw '请指定本机固定磁盘上的完整绝对路径。'
    }
    $item = Get-Item -LiteralPath $Path -Force
    if ($item.PSIsContainer -or $item.Length -gt 4MB -or $item.LinkType) { throw '不是受支持的普通配置文件。' }
    for ($part = $item.Directory; $null -ne $part; $part = $part.Parent) {
        if ($part.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw '路径包含重解析点。' }
    }
    # Strict decoding retains a possible UTF-8 BOM as U+FEFF for the round trip.
    $utf8.GetString([IO.File]::ReadAllBytes($Path))
}

# Walk strict JSON tokens, recording the original character offset instead of
# serializing the document (which could change numbers, escapes and whitespace).
function Read-Token {
    $m = $lexer.Match($state.Text, $state.Next)
    if (!$m.Success) { throw "JSON 无效，位置 $($state.Next)。" }
    $state.Next = $m.Index + $m.Length
    $state.Offset = $m.Groups[1].Index
    $state.Token = $m.Groups[1].Value
}

function Read-Value([int]$Depth, [string]$Scope) {
    if ($Depth -gt 64) { throw 'JSON 嵌套过深。' }
    if ($Scope -eq 'flag') {
        if ($state.Token -notin 'true','false') { throw 'handleFinder 必须是布尔值。' }
        $state.Flag = $state.Offset
        $state.Value = $state.Token
    }
    $obj = $state.Token -eq '{'
    if (!$obj -and $Scope -in 'root','switch') { throw '根节点和 featureSwitch 必须是对象。' }
    if (!$obj -and $state.Token -ne '[') {
        if ($state.Token -in ':',',','}',']') { throw '缺少 JSON 值。' }
        return
    }
    $end = if ($obj) { '}' } else { ']' }
    $keys = @{}
    Read-Token
    if ($state.Token -eq $end) { return }
    while ($true) {
        $child = 'other'
        if ($obj) {
            $key = $state.Token
            if ($key[0] -ne '"' -or $key.Contains('\') -or $keys.ContainsKey($key)) {
                throw '无效、转义或重复的 JSON 键。'
            }
            $keys[$key] = $true
            if ($Scope -eq 'root' -and $key.Equals('"featureSwitch"')) { $child = 'switch' }
            if ($Scope -eq 'switch' -and $key.Equals('"handleFinder"')) { $child = 'flag' }
            Read-Token
            if ($state.Token -ne ':') { throw '缺少冒号。' }
            Read-Token
        }
        Read-Value ($Depth + 1) $child
        Read-Token
        if ($state.Token -eq $end) { return }
        if ($state.Token -ne ',') { throw 'JSON 分隔符无效。' }
        Read-Token
    }
}

$utf8 = [Text.UTF8Encoding]::new($false, $true)
if (![IO.Path]::GetFileName($ConfigPath).Equals('engineConfig.json')) { throw '仅支持 engineConfig.json。' }
if (($Action -eq 'Restore') -ne $PSBoundParameters.ContainsKey('BackupPath')) { throw '仅恢复时必须指定 -BackupPath。' }
$text = Read-Config $ConfigPath
$lexer = [regex]'\G[ \r\n\t]*("(?:[^"\\\x00-\x1f]|\\(?:["\\/bfnrt]|u[0-9a-fA-F]{4}))*"|[{}\[\]:,]|true|false|null|-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?)'
$state = @{ Text = $text; Next = [int]$text.StartsWith([string][char]0xFEFF, [StringComparison]::Ordinal); Flag = -1 }
Read-Token
Read-Value 0 root
if ($text.Substring($state.Next) -match '[^ \r\n\t]' -or $state.Flag -lt 0) { throw 'JSON 存在多余内容或缺少 featureSwitch.handleFinder。' }
Write-Host "$ConfigPath`nfeatureSwitch.handleFinder = $($state.Value)"
if ($Action -eq 'Check') { return }
if ($Action -eq 'Apply') {
    if ($state.Value -eq 'false') { Write-Host '已为 false，无需修改。'; return }
    $new = $text.Remove($state.Flag,4).Insert($state.Flag,'false')
} else {
    if ($BackupPath -cnotmatch ('^' + [regex]::Escape($ConfigPath) + '\.apply\.[0-9a-f]{32}\.bak\z')) { throw '请选择本配置同目录的原始 Apply 备份。' }
    $new = Read-Config $BackupPath
    if ($state.Value -ne 'false' -or !$new.Equals($text.Remove($state.Flag,5).Insert($state.Flag,'true'))) {
        throw '当前配置与备份不匹配，拒绝覆盖其他变化。'
    }
    Write-Host "恢复来源：$BackupPath"
}
Assert-Closed
$confirm = $Action.ToUpperInvariant()
if ((Read-Host "确认微信 4.2.x 已退出，输入 $confirm 执行（其他输入取消）") -cne $confirm) { return }

$base = "$ConfigPath.$($Action.ToLowerInvariant()).$([guid]::NewGuid().ToString('N'))"
$temp = "$base.tmp"
$backup = "$base.bak"
$stream = [IO.File]::Open($temp, 'CreateNew', 'Write', 'None')
try {
    try {
        $bytes = $utf8.GetBytes($new)
        $stream.Write($bytes,0,$bytes.Length)
        $stream.Flush($true)
    } finally { $stream.Dispose() }
    Assert-Closed
    if (!(Read-Config $ConfigPath).Equals($text)) { throw '配置已变更，请重新检查。' }
    [IO.File]::Replace($temp,$ConfigPath,$backup)
    Write-Host "替换前备份：$backup"
    if (!(Read-Config $backup).Equals($text) -or !(Read-Config $ConfigPath).Equals($new)) {
        throw '写入后校验异常。请勿启动微信，请检查备份。'
    }
    Write-Host '已完成，请重启微信验证。'
} finally {
    if ([IO.File]::Exists($temp)) { [IO.File]::Delete($temp) }
}
