<#
.SYNOPSIS
  Helper utility for native Win32 control operations inside Feather App Runner.
.DESCRIPTION
  Provides direct Win32 message dispatching (WM_SETTEXT, BM_CLICK, WM_COMMAND, WM_CHAR)
  to automate controls in background, isolated, or offscreen windows without requiring
  monitor focus or mouse coordinates.
#>

if (-not ([System.Management.Automation.PSTypeName]'FeatherWin32Native').Type) {
    Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;

public class FeatherWin32Native {
    [DllImport("user32.dll", SetLastError = true)]
    public static extern IntPtr FindWindowEx(IntPtr hwndParent, IntPtr hwndChildAfter, string lpszClass, string lpszWindow);

    [DllImport("user32.dll", CharSet = CharSet.Auto)]
    public static extern IntPtr SendMessage(IntPtr hWnd, uint Msg, IntPtr wParam, string lParam);

    [DllImport("user32.dll")]
    public static extern IntPtr SendMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);

    [DllImport("user32.dll")]
    public static extern bool PostMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);
}
"@
}

function Find-ChildControl {
    param(
        [Parameter(Mandatory=$true)] [IntPtr]$ParentHwnd,
        [Parameter(Mandatory=$true)] [string]$ClassName,
        [string]$Title = $null
    )
    return [FeatherWin32Native]::FindWindowEx($ParentHwnd, [IntPtr]::Zero, $ClassName, $Title)
}

function Set-Win32Text {
    param(
        [Parameter(Mandatory=$true)] [IntPtr]$ControlHwnd,
        [Parameter(Mandatory=$true)] [string]$Text
    )
    # WM_SETTEXT = 0x000C
    $res = [FeatherWin32Native]::SendMessage($ControlHwnd, 0x000C, [IntPtr]::Zero, $Text)
    return $res
}

function Send-Win32Click {
    param(
        [Parameter(Mandatory=$true)] [IntPtr]$ButtonHwnd
    )
    # BM_CLICK = 0x00F5
    $res = [FeatherWin32Native]::SendMessage($ButtonHwnd, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero)
    return $res
}

function Send-Win32Command {
    param(
        [Parameter(Mandatory=$true)] [IntPtr]$WindowHwnd,
        [Parameter(Mandatory=$true)] [int]$CommandId
    )
    # WM_COMMAND = 0x0111
    $res = [FeatherWin32Native]::SendMessage($WindowHwnd, 0x0111, [IntPtr]$CommandId, [IntPtr]::Zero)
    return $res
}

function Send-Win32Chars {
    param(
        [Parameter(Mandatory=$true)] [IntPtr]$ControlHwnd,
        [Parameter(Mandatory=$true)] [string]$Text
    )
    # WM_CHAR = 0x0102
    foreach ($ch in $Text.ToCharArray()) {
        [FeatherWin32Native]::PostMessage($ControlHwnd, 0x0102, [IntPtr][int]$ch, [IntPtr]::Zero) | Out-Null
    }
}

function Get-Win32Text {
    param(
        [Parameter(Mandatory=$true)] [IntPtr]$ControlHwnd
    )
    # WM_GETTEXTLENGTH = 0x000E, WM_GETTEXT = 0x000D
    $len = [FeatherWin32Native]::SendMessage($ControlHwnd, 0x000E, [IntPtr]::Zero, [IntPtr]::Zero)
    if ($len -le 0) { return "" }
    $sb = New-Object System.Text.StringBuilder ([int]$len + 1)
    [FeatherWin32Native]::SendMessage($ControlHwnd, 0x000D, [IntPtr]([int]$len + 1), $sb) | Out-Null
    return $sb.ToString()
}