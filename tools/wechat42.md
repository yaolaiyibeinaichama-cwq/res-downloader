# Windows 微信 4.2.x：尝试切回视频号网页播放

如果视频号能播放，但下载器看不到视频，可参考 [上游 PR #611 的 FAQ](https://github.com/ltaoo/wx_channels_download/pull/611) 尝试此选项。它只把已有的 `featureSwitch.handleFinder` 从布尔值 `true` 改为 `false`。这不是微信官方开关，可能影响播放体验，也可能被微信更新或重启重置；不保证解决所有版本的抓取问题。正常使用时无需执行。

## 检查和修改

1. 自行确认是 Windows 微信 4.2.x，在微信应用数据目录中找到当前正在使用的 `engineConfig.json`。若不存在、出现多个副本且无法确定，或无法确认版本，请停止；不要自行新建。脚本不搜索磁盘、不检测版本，也不会随下载器启动。
2. 在本目录打开 Windows PowerShell 5.1，以普通用户身份执行下列命令。第一条只列出常见位置的候选配置和最后修改时间，不自动选择账号。将示例路径换成自己的实际绝对路径。默认只读，无备份、无写入。

   ```powershell
   Get-ChildItem "$env:APPDATA\Tencent\xwechat\radium\users\*\xworker\liteapp\local\packages\*\engineConfig\*\dist\engineConfig.json" | Format-List FullName, LastWriteTime
   $cfg = 'C:\实际微信应用数据目录\engineConfig.json'
   .\wechat42.ps1 -ConfigPath $cfg
   ```

3. 只有当前为 `true` 且希望尝试时，才从托盘完全退出微信，关闭配置编辑器。在整个操作期间保持退出。执行下列命令，核对显示的路径后输入 `APPLY`，其他输入取消。脚本不会结束进程。

   ```powershell
   .\wechat42.ps1 -ConfigPath $cfg -Action Apply
   ```

4. 保存输出的 `.apply.<编号>.bak` 完整路径，备份含原始配置，请勿分享。成功后启动下载器和微信，重新打开视频号验证。

## 恢复

完全退出微信，使用同一个 `$cfg`，将下面的 `$bak` 换成修改时输出的原始备份路径，核对后输入 `RESTORE`：

```powershell
$bak = 'C:\实际微信应用数据目录\engineConfig.json.apply.此处替换为实际编号.bak'
.\wechat42.ps1 -ConfigPath $cfg -Action Restore -BackupPath $bak
```

只有当前配置与该备份仅相差目标布尔值时才会恢复。恢复前的版本也会保留为 `.restore.<编号>.bak`。若微信已重写其他内容，脚本会拒绝覆盖；请先只读检查，若已为 `true` 则无需再恢复。否则应在微信退出后另行备份当前文件，人工对照，只恢复目标开关，不要整份覆盖新配置。

## 限制

仅支持本机固定磁盘上的普通文件、严格 UTF-8 JSON（可有 BOM）、不超过 4 MiB、嵌套不超过 64 层。重复键（含仅大小写不同）、含转义的键、缺失或类型异常的目标字段均会拒绝处理。脚本按原位置替换布尔值，保留其余字节，写入同目录临时文件后使用系统文件替换并备份，再校验内容。若出现替换或校验错误，先保持微信退出，检查原文件与同目录备份，不要反复执行。
