using System.Globalization;

namespace DrcomCli;

public static class AutoSwitch
{
    public static TimeSpan ParseTime(string s, TimeSpan fallback)
    {
        if (TimeSpan.TryParseExact(s?.Trim(), @"hh\:mm", CultureInfo.InvariantCulture, out var t)) return t;
        if (TimeSpan.TryParse(s?.Trim(), CultureInfo.InvariantCulture, out t)) return t;
        return fallback;
    }

    public static bool IsDay(TimeSpan now, TimeSpan start, TimeSpan end)
    {
        if (start == end) return true;
        if (start < end) return now >= start && now < end;   // e.g. 06:30 - 23:30
        return now >= start || now < end;                     // overnight window
    }

    public static Account? TargetAccount(AppConfig cfg, DateTime now)
    {
        var auto = cfg.Auto;
        var dayName = string.IsNullOrEmpty(auto.DayAccount)
            ? (cfg.Accounts.Count > 0 ? cfg.Accounts[0].Name : "")
            : auto.DayAccount;
        var nightName = string.IsNullOrEmpty(auto.NightAccount)
            ? (cfg.Accounts.Count > 1 ? cfg.Accounts[1].Name : dayName)
            : auto.NightAccount;

        var start = ParseTime(auto.DayStart, new TimeSpan(6, 30, 0));
        var end = ParseTime(auto.DayEnd, new TimeSpan(23, 30, 0));
        var name = IsDay(now.TimeOfDay, start, end) ? dayName : nightName;
        return cfg.Accounts.FirstOrDefault(a => a.Name.Equals(name, StringComparison.OrdinalIgnoreCase));
    }

    public static string Describe(AppConfig cfg, DateTime now)
    {
        var auto = cfg.Auto;
        var day = string.IsNullOrEmpty(auto.DayAccount) ? (cfg.Accounts.Count > 0 ? cfg.Accounts[0].Name : "(none)") : auto.DayAccount;
        var night = string.IsNullOrEmpty(auto.NightAccount) ? (cfg.Accounts.Count > 1 ? cfg.Accounts[1].Name : day) : auto.NightAccount;
        var t = TargetAccount(cfg, now);
        var next = t == null ? "(none)" : $"{t.Name} ({t.Username}{Isp.Resolve(t.Isp).Suffix})";
        return $"Day {auto.DayStart}-{auto.DayEnd} -> {day}; Night -> {night}; now {now:HH:mm} -> {next}; WLAN reset: off -> wait {auto.WlanResetSec}s -> on";
    }
}
