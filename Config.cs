using System.Text.Json;
using System.Text.Json.Serialization;

namespace DrcomCli;

public class Account
{
    public string Name { get; set; } = "";
    public string Username { get; set; } = "";
    public string Password { get; set; } = "";
    public string Isp { get; set; } = "campus";
}

public class AutoConfig
{
    public bool Enabled { get; set; } = false;
    public string DayStart { get; set; } = "06:30";
    public string DayEnd { get; set; } = "23:30";
    public string DayAccount { get; set; } = "";
    public string NightAccount { get; set; } = "";
    public int IntervalSec { get; set; } = 30;
    public int WlanResetSec { get; set; } = 3; // auto switch: WLAN off -> wait N sec -> on -> connect
    public bool ForceHotspot { get; set; } = false; // keep personal hotspot ON all the time
}

public class AppConfig
{
    public string PortalIp { get; set; } = "172.17.0.2";
    public string WlanProfile { get; set; } = "GXU-WLAN";
    public string DefaultAccount { get; set; } = "";
    public List<Account> Accounts { get; set; } = new();
    public AutoConfig Auto { get; set; } = new();
}

public static class ConfigStore
{
    private static readonly string Dir = System.IO.Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData), "drcom-cli");
    private static string FilePath = System.IO.Path.Combine(Dir, "config.json");

    /// <summary>Override config path (used when launched by the SYSTEM scheduled task).</summary>
    public static void SetPath(string path)
    {
        if (string.IsNullOrWhiteSpace(path)) return;
        FilePath = path;
    }

    private static readonly JsonSerializerOptions Opts = new()
    {
        WriteIndented = true,
        Encoder = System.Text.Encodings.Web.JavaScriptEncoder.UnsafeRelaxedJsonEscaping,
    };

    public static AppConfig Load()
    {
        try
        {
            if (File.Exists(FilePath))
                return JsonSerializer.Deserialize<AppConfig>(File.ReadAllText(FilePath), Opts) ?? new AppConfig();
        }
        catch { }
        return new AppConfig();
    }

    public static void Save(AppConfig cfg)
    {
        Directory.CreateDirectory(System.IO.Path.GetDirectoryName(FilePath)!);
        File.WriteAllText(FilePath, JsonSerializer.Serialize(cfg, Opts));
    }

    public static string Path => FilePath;
}

public static class Isp
{
    public static readonly (string Key, string Name, string Suffix, int Id)[] All =
    {
        ("campus", "校园网", "", 0),
        ("cmcc", "中国移动", "@cmcc", 2),
        ("telecom", "中国电信", "@telecom", 3),
        ("unicom", "中国联通", "@unicom", 4),
    };

    public static (string Key, string Name, string Suffix, int Id) Resolve(string key)
    {
        var k = key.Trim().ToLowerInvariant();
        foreach (var i in All)
            if (i.Key == k || i.Suffix == k || i.Name == key) return i;
        return All[0];
    }
}
