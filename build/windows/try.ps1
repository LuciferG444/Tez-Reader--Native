# Installs the app on a Windows computer, uses it for a moment and takes
# pictures of it. Used by the test on GitHub.
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path "$PSScriptRoot\..\..").Path
$shots = "$root\build\shots"
New-Item -ItemType Directory -Force $shots | Out-Null
$env:TEZ_DATA = "$env:TEMP\tez-try"
$env:TEZ_SITES = '1'
$env:TEZ_STACKS = "$env:TEMP\tez-stacks.txt"
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type @'
using System; using System.Runtime.InteropServices;
public struct Pt { public int X, Y; }
public struct Box { public int L; public int T; public int R; public int B; }
public class Win {
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern void keybd_event(byte k, byte s, uint f, IntPtr x);
  [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr h);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint f, int x, int y, int d, IntPtr e);
  [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h, ref Pt p);
  [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr h, out Box b);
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
Shot '1-novel'
$main = Main
# Windows lets a program take the front only after a key was pressed.
[Win]::keybd_event(0x7E, 0, 0, [IntPtr]::Zero); [Win]::keybd_event(0x7E, 0, 2, [IntPtr]::Zero)
"To the front: $([Win]::SetForegroundWindow($main)), window $main"
Start-Sleep 1
[System.Windows.Forms.SendKeys]::SendWait('{ENTER}'); Start-Sleep 2; [System.Windows.Forms.SendKeys]::SendWait('n'); Start-Sleep 2; Shot '2-names'
[System.Windows.Forms.SendKeys]::SendWait('^o'); Start-Sleep 3; Shot '3-open'
[System.Windows.Forms.SendKeys]::SendWait('{ESC}'); Start-Sleep 1

# A second start gives its file to the first one.
Copy-Item "$root\build\one.epub" "$root\build\two.epub"
Start-Process $exe -ArgumentList "`"$root\build\two.epub`"" -Wait
Start-Sleep 2
if ((Running) -ne 1) { throw "$(Running) copies are open after a second start" }
Shot '4-second-start'

# Be a Writer: a new novel, a few words, and its table of contents.
function Click($x, $y) {
  $q = New-Object Pt; $q.X = $x; $q.Y = $y
  [Win]::ClientToScreen($main, [ref]$q) | Out-Null
  [Win]::SetCursorPos($q.X, $q.Y) | Out-Null; Start-Sleep -Milliseconds 300
  [Win]::mouse_event(2, 0, 0, 0, [IntPtr]::Zero); [Win]::mouse_event(4, 0, 0, 0, [IntPtr]::Zero); Start-Sleep 1
}

# Full screen: the handle at the top brings the options back.
[System.Windows.Forms.SendKeys]::SendWait('{ENTER}'); Start-Sleep 2
[System.Windows.Forms.SendKeys]::SendWait('{F11}'); Start-Sleep 2
$mid = [int]([System.Windows.Forms.Screen]::PrimaryScreen.Bounds.Width / 2)
[Win]::SetCursorPos($mid, 9) | Out-Null; Start-Sleep 1; Shot '11-full'
[Win]::mouse_event(2, 0, 0, 0, [IntPtr]::Zero); [Win]::mouse_event(4, 0, 0, 0, [IntPtr]::Zero); Start-Sleep 1; Shot '12-options'
[System.Windows.Forms.SendKeys]::SendWait('{F11}'); Start-Sleep 2

Click 42 57

# A novel from a link, from a stand-in site on this computer.
$site = Start-Process "$root\build\testsite.exe" -PassThru -WindowStyle Hidden
Set-Clipboard 'http://127.0.0.1:8099/fiction/77/harbour-lights'
[System.Windows.Forms.SendKeys]::SendWait('^v'); Start-Sleep 5; Shot '8-link'
[System.Windows.Forms.SendKeys]::SendWait('{ENTER}'); Start-Sleep 12; Shot '9-got'
$i = Get-ChildItem $env:TEZ_DATA -Recurse -Filter web.json | Get-Content -Raw | ConvertFrom-Json
if ($i.chapters.Count -ne 30) { throw "got $($i.chapters.Count) of 30 chapters" }
Invoke-RestMethod http://127.0.0.1:8099/more | Out-Null
Click 27 15; Click 120 111; Start-Sleep 8; Shot '10-new'
$i = Get-ChildItem $env:TEZ_DATA -Recurse -Filter web.json | Get-Content -Raw | ConvertFrom-Json
if ($i.chapters.Count -ne 35) { throw "after new chapters came out there are $($i.chapters.Count), not 35" }
Stop-Process $site

$b = New-Object Box; [Win]::GetClientRect($main, [ref]$b) | Out-Null
Shot '13-library'; Click ($b.R - 70) 62 # the blue button at the top right
[System.Windows.Forms.SendKeys]::SendWait('The Salt Road{ENTER}'); Start-Sleep 2
foreach ($k in '"Eleven," she said.', '{ENTER}', '^{i}', 'Nobody', '^{i}', ' answered.') { [System.Windows.Forms.SendKeys]::SendWait($k); Start-Sleep -Milliseconds 200 }; Start-Sleep 2; Shot '6-writer'
[System.Windows.Forms.SendKeys]::SendWait('{ENTER}'); [System.Windows.Forms.SendKeys]::SendWait('They recieve teh letter today.'); Start-Sleep 3; Shot '14-spelling'
[System.Windows.Forms.SendKeys]::SendWait('{F9}'); Start-Sleep 1; Shot '15-focus'; [System.Windows.Forms.SendKeys]::SendWait('{F9}'); Start-Sleep 1

# A copied picture is pasted.
$pic = New-Object System.Drawing.Bitmap 300, 200
$g = [System.Drawing.Graphics]::FromImage($pic); $g.Clear([System.Drawing.Color]::Orange); $g.FillRectangle([System.Drawing.Brushes]::Navy, 0, 0, 300, 60); $g.Dispose()
[System.Windows.Forms.Clipboard]::SetImage($pic)
[System.Windows.Forms.SendKeys]::SendWait('^v'); Start-Sleep 3; Shot '16-pasted'
$got = @(Get-ChildItem $env:TEZ_DATA, "$HOME\Tez Reader Library" -Recurse -ErrorAction SilentlyContinue | Where-Object { $_.FullName -match 'pictures' -and $_.Extension -match 'png|jpg' })
if ($got.Count -lt 1) { throw 'the copied picture was not pasted' }
[System.Windows.Forms.SendKeys]::SendWait('{ESC}'); Start-Sleep 1
Click 85 57; Start-Sleep 1; Shot '7-contents'
Click ($b.R - 62) 17; Shot '17-theme'; [System.Windows.Forms.SendKeys]::SendWait('{ESC}'); Start-Sleep 1
$text = Get-ChildItem $env:TEZ_DATA, "$HOME\Tez Reader Library" -Recurse -Filter *.html -ErrorAction SilentlyContinue | Where-Object FullName -Match 'chapters' | Get-Content -Raw
"Written: $text"
if ("$text" -notmatch 'Eleven.*Nobody.*answered') { throw 'the chapter was not saved' }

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
