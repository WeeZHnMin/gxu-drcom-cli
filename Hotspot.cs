using Windows.Networking.Connectivity;
using Windows.Networking.NetworkOperators;

namespace DrcomCli;

public static class Hotspot
{
    private static NetworkOperatorTetheringManager? MakeManager()
    {
        var profiles = NetworkInformation.GetConnectionProfiles();
        // Prefer the WLAN profile (falls back to any profile)
        var p = profiles.FirstOrDefault(x => x.ProfileName == "GXU-WLAN") ?? profiles.FirstOrDefault();
        if (p == null) return null;
        try { return NetworkOperatorTetheringManager.CreateFromConnectionProfile(p); }
        catch { return null; }
    }

    public static string State()
    {
        try
        {
            var m = MakeManager();
            if (m == null) return "n/a";
            var st = m.TetheringOperationalState;
            return st switch
            {
                TetheringOperationalState.On => "On",
                TetheringOperationalState.Off => "Off",
                TetheringOperationalState.InTransition => "InTransition",
                TetheringOperationalState.Unknown => "Unknown",
                _ => st.ToString(),
            };
        }
        catch { return "n/a"; }
    }

    public static async Task<bool> StartAsync()
    {
        try
        {
            var m = MakeManager();
            if (m == null) return false;
            var r = await m.StartTetheringAsync();
            return r.Status == TetheringOperationStatus.Success;
        }
        catch { return false; }
    }

    public static async Task<bool> StopAsync()
    {
        try
        {
            var m = MakeManager();
            if (m == null) return false;
            var r = await m.StopTetheringAsync();
            return r.Status == TetheringOperationStatus.Success;
        }
        catch { return false; }
    }

    /// <summary>Called from the auto loop: if ForceHotspot is enabled and the hotspot is off, turn it on.</summary>
    public static async Task<bool> EnforceAsync()
    {
        var st = State();
        if (st == "On") return true;
        return await StartAsync();
    }
}
