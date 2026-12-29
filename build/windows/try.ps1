# Installs the app on a Windows computer, uses it for a moment and takes
# pictures of it. Used by the test on GitHub.
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path "$PSScriptRoot\..\..").Path
$shots = "$root\build\shots"
New-Item -ItemType Directory -Force $shots | Out-Null
$env:TEZ_DATA = "$env:TEMP\tez-try"
$env:TEZ_STACKS = "$env:TEMP\tez-stacks.txt"
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type @'
using System; using System.Runtime.InteropServices;
public class Win {
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern void keybd_event(byte k, byte s, uint f, IntPtr x);
  [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr h);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
}
'@
function Shot($name) {
  $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  $i = New-Object System.Drawing.Bitmap $b.Width, $b.Height
  [System.Drawing.Graphics]::FromImage($i).CopyFromScreen(0, 0, 0, 0, $i.Size)
  $i.Save("$shots\$name.png")
  # A small copy goes into the log, to look at without downloading.
  $m = New-Object System.IO.MemoryStream
  (New-Object System.Drawing.Bitmap $i, ([int]($b.Width * 0.7)), ([int]($b.Height * 0.7))).Save($m, [System.Drawing.Imaging.ImageFormat]::Jpeg)
  "SHOT $name " + [Convert]::ToBase64String($m.ToArray())
}
function Running { @(Get-Process TezReader-Native -ErrorAction SilentlyContinue).Count }

Start-Process "$root\build\bin\TezReader-Native-Setup.exe" -ArgumentList '/S' -Wait
$exe = "$env:LOCALAPPDATA\Programs\TezReaderNative\TezReader-Native.exe"
if (!(Test-Path $exe)) { throw 'the installer did not install the app' }

$t = Get-Date
Start-Process $exe -ArgumentList "`"$root\build\one.epub`""
function Main { $q = Get-Process TezReader-Native -ErrorAction SilentlyContinue | Select-Object -First 1; if ($q) { $q.MainWindowHandle } else { 0 } }
while ((Main) -eq 0) {
  if (((Get-Date) - $t).TotalSeconds -gt 30) { Shot 'failed'; throw 'no window came up' }
  Start-Sleep -Milliseconds 50
}
"The window came up after $([int]((Get-Date) - $t).TotalMilliseconds) ms"
Start-Sleep 5
Shot '1-reading'
$main = Main
# Windows lets a program take the front only after a key was pressed.
[Win]::keybd_event(0x7E, 0, 0, [IntPtr]::Zero); [Win]::keybd_event(0x7E, 0, 2, [IntPtr]::Zero)
"To the front: $([Win]::SetForegroundWindow($main)), window $main"
Start-Sleep 1
[System.Windows.Forms.SendKeys]::SendWait('n'); Start-Sleep 2; Shot '2-names'
[System.Windows.Forms.SendKeys]::SendWait('^o'); Start-Sleep 3; Shot '3-open'
[System.Windows.Forms.SendKeys]::SendWait('{ESC}'); Start-Sleep 1

# A second start gives its file to the first one.
Copy-Item "$root\build\one.epub" "$root\build\two.epub"
Start-Process $exe -ArgumentList "`"$root\build\two.epub`"" -Wait
Start-Sleep 2
if ((Running) -ne 1) { throw "$(Running) copies are open after a second start" }
Shot '4-second-start'
$p = Get-Process TezReader-Native
"It uses $([int]($p.WorkingSet64 / 1MB)) MB of memory"

[Win]::PostMessage($main, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
if (!$p.WaitForExit(8000)) {
  Shot '5-not-closed'
  "Window $main, enabled $([Win]::IsWindowEnabled($main)), now $(Main), answers $((Get-Process TezReader-Native).Responding)"
  Get-Content $env:TEZ_STACKS
  throw 'the app did not close'
}
if (!(Test-Path "$env:TEZ_DATA\native.json")) { throw 'the settings were not saved' }

Start-Process "$env:LOCALAPPDATA\Programs\TezReaderNative\uninstall.exe" -ArgumentList '/S' -Wait
Start-Sleep 4
if (Test-Path $exe) { throw 'the app is still there after uninstalling' }
'All good.'
