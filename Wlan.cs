using System.Diagnostics;
using System.Net;
using System.Net.NetworkInformation;
using System.Net.Sockets;
using Windows.Devices.Radios;

namespace DrcomCli;

public record WlanInfo(bool RadioOn, bool Connected, string Ssid, string IpAddress, string Mac, string Gateway, string Status);

public static class Wlan
{
    public static async Task<WlanInfo> GetInfoAsync(string profile = "GXU-WLAN")
    {
        bool radioOn = false;
        try
        {
            var radios = await Radio.GetRadiosAsync();
            var wifi = radios.FirstOrDefault(r => r.Kind == RadioKind.WiFi);
            radioOn = wifi != null && wifi.State == RadioState.On;
        }
        catch { }

        bool connected = false;
        string ssid = "", ip = "", mac = "", gw = "", status = "Disconnected";

        try
        {
            var adapters = NetworkInterface.GetAllNetworkInterfaces();
            var wlan = adapters.FirstOrDefault(a => a.Name.Contains("WLAN", StringComparison.OrdinalIgnoreCase) ||
                                                    a.Description.Contains("Wireless", StringComparison.OrdinalIgnoreCase));
            if (wlan != null)
            {
                status = wlan.OperationalStatus.ToString();
                connected = wlan.OperationalStatus == OperationalStatus.Up;
                mac = string.Join(":", wlan.GetPhysicalAddress().GetAddressBytes().Select(b => b.ToString("X2"))).ToLowerInvariant();
                var props = wlan.GetIPProperties();
                var uni = props.UnicastAddresses.FirstOrDefault(u => u.Address.AddressFamily == AddressFamily.InterNetwork);
                if (uni != null) ip = uni.Address.ToString();
                var gwAddr = props.GatewayAddresses.FirstOrDefault(g => g.Address.AddressFamily == AddressFamily.InterNetwork);
                if (gwAddr != null) gw = gwAddr.Address.ToString();
            }
        }
        catch { }

        try { ssid = RunNetshSsid(); } catch { }

        return new WlanInfo(radioOn, connected, ssid, ip, mac, gw, status);
    }

    private static string RunNetshSsid()
    {
        var psi = new ProcessStartInfo("netsh", "wlan show interfaces")
        {
            RedirectStandardOutput = true,
            UseShellExecute = false,
            CreateNoWindow = true,
            StandardOutputEncoding = System.Text.Encoding.UTF8,
        };
        using var p = Process.Start(psi)!;
        var output = p.StandardOutput.ReadToEnd();
        p.WaitForExit(5000);
        // Locale-safe: line contains "SSID" and ':' and does NOT contain "BSSID"
        foreach (var line in output.Split('\n'))
        {
            if (line.Contains("BSSID", StringComparison.Ordinal)) continue;
            if (!line.Contains("SSID", StringComparison.Ordinal)) continue;
            var idx = line.IndexOf(':');
            if (idx < 0) continue;
            var val = line[(idx + 1)..].Trim();
            if (!string.IsNullOrEmpty(val)) return val;
        }
        return "";
    }

    /// <summary>Currently connected SSID (empty if not connected).</summary>
    public static async Task<string> GetConnectedSsidAsync()
    {
        var info = await GetInfoAsync();
        return info.Connected ? info.Ssid : "";
    }

    /// <summary>Scan for visible SSIDs via netsh wlan show networks (may be empty right after radio on).</summary>
    public static string[] ScanSsid()
    {
        try
        {
            var psi = new ProcessStartInfo("netsh", "wlan show networks mode=bssid")
            {
                RedirectStandardOutput = true,
                UseShellExecute = false,
                CreateNoWindow = true,
                StandardOutputEncoding = System.Text.Encoding.UTF8,
            };
            using var p = Process.Start(psi)!;
            var output = p.StandardOutput.ReadToEnd();
            p.WaitForExit(8000);
            var list = new List<string>();
            foreach (var line in output.Split('\n'))
            {
                if (line.Contains("BSSID", StringComparison.Ordinal)) continue;
                if (!line.Contains("SSID", StringComparison.Ordinal)) continue;
                var idx = line.IndexOf(':');
                if (idx < 0) continue;
                var val = line[(idx + 1)..].Trim();
                if (!string.IsNullOrEmpty(val) && !list.Contains(val)) list.Add(val);
            }
            return list.ToArray();
        }
        catch { return Array.Empty<string>(); }
    }

    /// <summary>
    /// True only when the WLAN is currently connected to the expected SSID AND
    /// that SSID is visible in the scan list. Nothing (switch/logout/login) may run otherwise.
    /// </summary>
    public static async Task<bool> IsInExpectedEnvironmentAsync(string profile = "GXU-WLAN")
    {
        var ssid = await GetConnectedSsidAsync();
        if (!string.Equals(ssid, profile, StringComparison.Ordinal)) return false;
        var scanned = ScanSsid();
        return scanned.Any(s => string.Equals(s, profile, StringComparison.Ordinal));
    }

    public static async Task<bool> SetRadioAsync(bool on)
    {
        var radios = await Radio.GetRadiosAsync();
        var wifi = radios.FirstOrDefault(r => r.Kind == RadioKind.WiFi);
        if (wifi == null) return false;
        var res = await wifi.SetStateAsync(on ? RadioState.On : RadioState.Off);
        return res == RadioAccessStatus.Allowed;
    }

    public static bool ConnectProfile(string profile)
    {
        var psi = new ProcessStartInfo("netsh", $"wlan connect name=\"{profile}\"")
        {
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
            CreateNoWindow = true,
            StandardOutputEncoding = System.Text.Encoding.UTF8,
        };
        using var p = Process.Start(psi)!;
        p.StandardOutput.ReadToEnd();
        p.WaitForExit(8000);
        return p.ExitCode == 0;
    }

    /// <summary>Repeatedly try connecting the profile until associated or timeout.</summary>
    public static async Task<bool> ConnectAndWaitAsync(string profile, int timeoutSec = 25)
    {
        var deadline = DateTime.UtcNow.AddSeconds(timeoutSec);
        var lastTry = DateTime.MinValue;
        while (DateTime.UtcNow < deadline)
        {
            var info = await GetInfoAsync(profile);
            if (info.Connected && !string.IsNullOrEmpty(info.IpAddress) && info.IpAddress.StartsWith("10."))
                return true;
            if ((DateTime.UtcNow - lastTry).TotalSeconds >= 4)
            {
                ConnectProfile(profile);
                lastTry = DateTime.UtcNow;
            }
            await Task.Delay(1000);
        }
        return false;
    }

    public static async Task<bool> WaitForIpAsync(int timeoutSec = 15)
    {
        var deadline = DateTime.UtcNow.AddSeconds(timeoutSec);
        while (DateTime.UtcNow < deadline)
        {
            try
            {
                var adapters = NetworkInterface.GetAllNetworkInterfaces();
                var wlan = adapters.FirstOrDefault(a => a.Name.Contains("WLAN", StringComparison.OrdinalIgnoreCase));
                if (wlan != null && wlan.OperationalStatus == OperationalStatus.Up)
                {
                    var uni = wlan.GetIPProperties().UnicastAddresses
                        .FirstOrDefault(u => u.Address.AddressFamily == AddressFamily.InterNetwork);
                    if (uni != null && uni.Address.ToString().StartsWith("10.")) return true;
                }
            }
            catch { }
            await Task.Delay(1000);
        }
        return false;
    }
}
