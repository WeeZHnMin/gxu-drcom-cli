using System.Text;

namespace DrcomCli;

public static class Program
{
    private static string _portalIp = "172.17.0.2";

    public static async Task<int> Main(string[] args)
    {
        Console.OutputEncoding = Encoding.UTF8;
        try { Console.InputEncoding = Encoding.UTF8; } catch { }
        try { Encoding.RegisterProvider(CodePagesEncodingProvider.Instance); } catch { }

        // --config <path> : override config location (used when launched by the SYSTEM start-up task)
        for (int i = 0; i < args.Length - 1; i++)
        {
            if (args[i] == "--config") { ConfigStore.SetPath(args[i + 1]); break; }
        }
        var cfg = ConfigStore.Load();
        _portalIp = cfg.PortalIp;

        // hidden diagnostic: write radio/netsh probe result to file (used to verify SYSTEM session capabilities)
        if (args.Contains("--probe"))
        {
            var outPath = args.SkipWhile(a => a != "--probe").Skip(1).FirstOrDefault() ?? "probe.log";
            try
            {
                var info = await Wlan.GetInfoAsync(cfg.WlanProfile);
                var ssids = string.Join(",", Wlan.ScanSsid());
                var lines = new[]
                {
                    $"time={DateTime.Now:yyyy-MM-dd HH:mm:ss}",
                    $"user={Environment.UserName}",
                    $"radioOn={info.RadioOn}",
                    $"connected={info.Connected}",
                    $"ssid={info.Ssid}",
                    $"ip={info.IpAddress}",
                    $"scan={ssids}",
                };
                System.IO.File.WriteAllLines(outPath, lines);
            }
            catch (Exception ex)
            {
                try { System.IO.File.WriteAllText(outPath, "ERR " + ex + "\n"); } catch { }
            }
            return 0;
        }

        // hidden elevated / SYSTEM sub-commands (may be preceded by --config <path>)
        if (args.Contains("--auto-run"))
            return await AutoRunAsync(cfg);

        if (args.Length >= 2 && args[0] == "--wlan-radio")
        {
            var on = args[1] == "on";
            var ok = await Wlan.SetRadioAsync(on);
            if (ok && on)
            {
                await Task.Delay(1500); // let adapter come up
                await Wlan.ConnectAndWaitAsync(cfg.WlanProfile, 25);
            }
            return ok ? 0 : 2;
        }

        if (args.Length == 0)
            return await MenuAsync(cfg);

        return args[0].ToLowerInvariant() switch
        {
            "status" => await StatusAsync(cfg),
            "login" => await LoginCmdAsync(cfg, args.Skip(1).ToArray()),
            "logout" => await LogoutCmdAsync(cfg),
            "switch" => await SwitchCmdAsync(cfg, args.Skip(1).ToArray()),
            "wlan" => await WlanCmdAsync(cfg, args.Skip(1).ToArray()),
            "account" => await AccountCmdAsync(cfg, args.Skip(1).ToArray()),
            "auto" => await AutoCmdAsync(cfg, args.Skip(1).ToArray()),
            "stress" => await StressCmdAsync(cfg, args.Skip(1).ToArray()),
            "hotspot" => await HotspotCmdAsync(cfg, args.Skip(1).ToArray()),
            _ => await MenuAsync(cfg),
        };
    }

    // ---------------- helpers ----------------

    private static async Task<PortalClient> MakeClientAsync(AppConfig cfg)
    {
        var info = await Wlan.GetInfoAsync(cfg.WlanProfile);
        var client = new PortalClient { PortalIp = cfg.PortalIp, BindIp = info.IpAddress };
        if (!string.IsNullOrEmpty(info.IpAddress))
        {
            var ip = await client.ResolvePortalIp(info.IpAddress);
            if (ip != null) client.PortalIp = ip;
        }
        return client;
    }

    /// <summary>All actions (login/logout/switch/auto) require the WLAN to be on GXU-WLAN.
    /// If not in that environment, stay silent and skip.</summary>
    private static async Task<bool> InExpectedEnvAsync(AppConfig cfg, bool quiet = true)
    {
        try { return await Wlan.IsInExpectedEnvironmentAsync(cfg.WlanProfile); }
        catch { return false; }
    }

    /// <summary>Ensure portal responds; if not, reconnect WLAN and rebuild client.</summary>
    private static async Task<PortalClient> MakeClientWithRecoveryAsync(AppConfig cfg)
    {
        var client = await MakeClientAsync(cfg);
        if (await client.PortalReachable()) return client;

        Console.WriteLine("Portal not responding, reconnecting WLAN ...");
        Wlan.ConnectProfile(cfg.WlanProfile);
        await Task.Delay(1500);
        await Wlan.ConnectAndWaitAsync(cfg.WlanProfile, 20);
        await Task.Delay(1000);
        return await MakeClientAsync(cfg);
    }

    private static string FmtBytes(long b)
    {
        if (b < 1024) return $"{b} B";
        if (b < 1024 * 1024) return $"{b / 1024.0:F1} KB";
        if (b < 1024L * 1024 * 1024) return $"{b / 1024.0 / 1024:F2} MB";
        return $"{b / 1024.0 / 1024 / 1024:F2} GB";
    }

    private static string FmtTime(int sec)
    {
        var ts = TimeSpan.FromSeconds(Math.Max(0, sec));
        return $"{(int)ts.TotalHours}h {ts.Minutes}m {ts.Seconds}s";
    }

    // ---------------- status ----------------

    private static async Task<int> StatusAsync(AppConfig cfg)
    {
        var info = await Wlan.GetInfoAsync(cfg.WlanProfile);
        Console.WriteLine("=== WLAN ===");
        Console.WriteLine($"  Radio:      {(info.RadioOn ? "On" : "Off")}");
        Console.WriteLine($"  Adapter:    {info.Status}");
        Console.WriteLine($"  SSID:       {(string.IsNullOrEmpty(info.Ssid) ? "-" : info.Ssid)}");
        Console.WriteLine($"  IP:         {(string.IsNullOrEmpty(info.IpAddress) ? "-" : info.IpAddress)}");
        Console.WriteLine($"  Gateway:    {(string.IsNullOrEmpty(info.Gateway) ? "-" : info.Gateway)}");
        Console.WriteLine($"  MAC:        {(string.IsNullOrEmpty(info.Mac) ? "-" : info.Mac)}");

        if (string.IsNullOrEmpty(info.IpAddress) || !info.RadioOn)
        {
            Console.WriteLine("WLAN not connected. Use 'wlan on' first.");
            return 1;
        }

        var client = await MakeClientWithRecoveryAsync(cfg);
        Console.WriteLine($"  Portal:     {client.PortalIp}");

        Console.WriteLine("\n=== ACCOUNT ===");
        try
        {
            var acc = await client.GetAccountStatus();
            if (acc != null)
            {
                var ispName = "校园网";
                var pure = acc.Uid;
                foreach (var i in Isp.All)
                {
                    if (i.Suffix != "" && acc.Uid.EndsWith(i.Suffix, StringComparison.OrdinalIgnoreCase))
                    { ispName = i.Name; pure = acc.Uid[..^i.Suffix.Length]; break; }
                }
                Console.WriteLine($"  Account:    {pure}");
                Console.WriteLine($"  ISP:        {ispName}");
                if (!string.IsNullOrEmpty(acc.Name)) Console.WriteLine($"  Name:       {acc.Name}");
                Console.WriteLine($"  Used time:  {acc.TimeMin} min");
                Console.WriteLine($"  Used flow:  {FmtBytes(acc.FlowKb * 1024)}");
                if (acc.HasBalance) Console.WriteLine($"  Balance:    RMB {acc.FeeRaw / 10000.0:F2}");
                Console.WriteLine($"  Last login: {(string.IsNullOrEmpty(acc.Stime) ? "-" : acc.Stime)}");
                Console.WriteLine($"  Last logout:{(string.IsNullOrEmpty(acc.Etime) ? " -" : " " + acc.Etime)}");
                Console.WriteLine($"  Package:    (not available from portal)");
                Console.WriteLine($"  Refresh:    (not available from portal)");
            }
        }
        catch (Exception ex) { Console.WriteLine($"  Query failed: {ex.Message}"); }

        Console.WriteLine("\n=== ONLINE ===");
        try
        {
            var st = await client.OnlineList();
            if (!st.Online)
            {
                Console.WriteLine("  (not online)");
            }
            else
            {
                foreach (var s in st.Sessions)
                {
                    var note = s.IsPerceive ? " [无感知/残留]" : s.IsRadius ? " [RADIUS]" : "";
                    var ispName = "校园网";
                    var pure = s.Account;
                    foreach (var i in Isp.All)
                    {
                        if (i.Suffix != "" && s.Account.EndsWith(i.Suffix, StringComparison.OrdinalIgnoreCase))
                        {
                            ispName = i.Name;
                            pure = s.Account[..^i.Suffix.Length];
                            break;
                        }
                    }
                    Console.WriteLine($"  Account:    {pure}{note}");
                    Console.WriteLine($"  ISP:        {ispName}");
                    Console.WriteLine($"  Login time: {s.OnlineTime}");
                    Console.WriteLine($"  Duration:   {FmtTime(s.TimeLong)}");
                    Console.WriteLine($"  Upload:     {FmtBytes(s.UpBytes)}");
                    Console.WriteLine($"  Download:   {FmtBytes(s.DownBytes)}");
                    Console.WriteLine($"  Total:      {FmtBytes(s.UpBytes + s.DownBytes)}");
                    Console.WriteLine($"  MAC:        {s.Mac}");
                }
            }
        }
        catch (Exception ex)
        {
            Console.WriteLine($"  Query failed: {ex.Message}");
        }
        return 0;
    }

    // ---------------- login / logout / switch ----------------

    private static Account? PickAccount(AppConfig cfg, string? name)
    {
        if (!string.IsNullOrEmpty(name))
            return cfg.Accounts.FirstOrDefault(a => a.Name.Equals(name, StringComparison.OrdinalIgnoreCase) || a.Username == name);
        if (!string.IsNullOrEmpty(cfg.DefaultAccount))
            return cfg.Accounts.FirstOrDefault(a => a.Name == cfg.DefaultAccount) ?? cfg.Accounts.FirstOrDefault();
        return cfg.Accounts.FirstOrDefault();
    }

    private static async Task<int> LoginCmdAsync(AppConfig cfg, string[] args)
    {
        if (!await InExpectedEnvAsync(cfg)) return 0; // silent skip
        var acct = PickAccount(cfg, args.Length > 0 ? args[0] : null);
        if (acct == null) { Console.WriteLine("No account. Use 'account add' first."); return 1; }
        return await DoLoginAsync(cfg, acct);
    }

    private static async Task<int> DoLoginAsync(AppConfig cfg, Account acct)
    {
        var client = await MakeClientWithRecoveryAsync(cfg);
        if (string.IsNullOrEmpty(client.BindIp)) { Console.WriteLine("WLAN not connected / no IP."); return 1; }
        var isp = Isp.Resolve(acct.Isp);
        Console.WriteLine($"Logging in as {acct.Username} ({isp.Name}) ...");
        var r = await client.Login(acct.Username, acct.Password, isp.Suffix);
        Console.WriteLine($"  result: {(r.Ok ? "OK" : "FAIL")} - {r.Message}");
        return r.Ok ? 0 : 1;
    }

    private static async Task<int> LogoutCmdAsync(AppConfig cfg)
    {
        if (!await InExpectedEnvAsync(cfg)) return 0; // silent skip
        var client = await MakeClientWithRecoveryAsync(cfg);
        if (string.IsNullOrEmpty(client.BindIp)) { Console.WriteLine("WLAN not connected / no IP."); return 1; }

        var st = await client.OnlineList();
        if (!st.Online)
        {
            Console.WriteLine("Logout: already offline.");
            return 0;
        }

        // retry logout until it reports success or the session is actually gone
        for (int attempt = 1; attempt <= 8; attempt++)
        {
            var r = await client.Logout();
            Console.WriteLine($"Logout attempt {attempt}: {(r.Ok ? "OK" : "FAIL")} - {r.Message}");
            await Task.Delay(1500);
            st = await client.OnlineList();
            if (!st.Online) { Console.WriteLine("Logout: OK (session cleared)."); return 0; }
            await Task.Delay(1500);
        }
        Console.WriteLine("Logout: FAILED after retries (session residue remains).");
        return 1;
    }

    private static async Task<int> SwitchCmdAsync(AppConfig cfg, string[] args)
    {
        if (!await InExpectedEnvAsync(cfg)) return 0; // silent skip
        var acct = PickAccount(cfg, args.Length > 0 ? args[0] : null);
        if (acct == null) { Console.WriteLine("No account. Use 'account add' first."); return 1; }
        return await SwitchCoreAsync(cfg, acct);
    }

    // ---------------- wlan ----------------

    private static async Task<int> WlanCmdAsync(AppConfig cfg, string[] args)
    {
        var sub = args.Length > 0 ? args[0].ToLowerInvariant() : "status";
        if (sub == "status")
        {
            var info = await Wlan.GetInfoAsync(cfg.WlanProfile);
            Console.WriteLine($"Radio: {(info.RadioOn ? "On" : "Off")} | Adapter: {info.Status} | SSID: {info.Ssid} | IP: {info.IpAddress}");
            return 0;
        }
        if (sub != "on" && sub != "off") { Console.WriteLine("Usage: wlan on|off|status"); return 1; }

        var elevated = Elevation.IsAdmin() ? (await Wlan.SetRadioAsync(sub == "on")) : Elevation.RunElevated($"--wlan-radio {sub}") == 0;
        if (!elevated) { Console.WriteLine("Failed (UAC declined or radio change not allowed)."); return 1; }

        if (sub == "on")
        {
            Console.WriteLine("Connecting to " + cfg.WlanProfile + " ...");
            await Wlan.ConnectAndWaitAsync(cfg.WlanProfile, 25);
        }
        var after = await Wlan.GetInfoAsync(cfg.WlanProfile);
        Console.WriteLine($"WLAN radio: {(after.RadioOn ? "On" : "Off")} | Adapter: {after.Status} | SSID: {after.Ssid} | IP: {after.IpAddress}");
        return 0;
    }

    // ---------------- accounts ----------------

    private static async Task<int> AccountCmdAsync(AppConfig cfg, string[] args)
    {
        var sub = args.Length > 0 ? args[0].ToLowerInvariant() : "list";
        if (sub == "list")
        {
            if (cfg.Accounts.Count == 0) { Console.WriteLine("(no accounts)"); return 0; }
            Console.WriteLine("Name\tUsername\tISP");
            foreach (var a in cfg.Accounts) Console.WriteLine($"{a.Name}\t{a.Username}\t{Isp.Resolve(a.Isp).Name}");
            return 0;
        }
        if (sub == "add")
        {
            Console.Write("Name: "); var name = Console.ReadLine()?.Trim() ?? "";
            Console.Write("Username: "); var user = Console.ReadLine()?.Trim() ?? "";
            Console.Write("Password: "); var pass = Console.ReadLine() ?? "";
            Console.Write("ISP (campus/cmcc/telecom/unicom): "); var isp = Console.ReadLine()?.Trim() ?? "campus";
            if (name == "" || user == "") { Console.WriteLine("Name and username required."); return 1; }
            cfg.Accounts.RemoveAll(a => a.Name.Equals(name, StringComparison.OrdinalIgnoreCase));
            cfg.Accounts.Add(new Account { Name = name, Username = user, Password = pass, Isp = Isp.Resolve(isp).Key });
            ConfigStore.Save(cfg);
            Console.WriteLine($"Saved to {ConfigStore.Path}");
            return 0;
        }
        if (sub == "rm")
        {
            var name = args.Length > 1 ? args[1] : "";
            var n = cfg.Accounts.RemoveAll(a => a.Name.Equals(name, StringComparison.OrdinalIgnoreCase) || a.Username == name);
            ConfigStore.Save(cfg);
            Console.WriteLine(n > 0 ? "Removed." : "Not found.");
            return n > 0 ? 0 : 1;
        }
        Console.WriteLine("Usage: account list|add|rm <name>");
        return 1;
    }

    // ---------------- stress test ----------------

    private static async Task<int> StressCmdAsync(AppConfig cfg, string[] args)
    {
        int rounds = 10;
        if (args.Length > 0 && int.TryParse(args[0], out var n) && n > 0) rounds = n;
        if (cfg.Accounts.Count == 0) { Console.WriteLine("No accounts. Add one first."); return 1; }

        var dir = System.IO.Path.GetDirectoryName(ConfigStore.Path)!;
        var logFile = System.IO.Path.Combine(dir, "stress.log");
        void Log(string m)
        {
            var line = $"[{DateTime.Now:HH:mm:ss.fff}] {m}";
            Console.WriteLine(line);
            try { System.IO.File.AppendAllText(logFile, line + Environment.NewLine); } catch { }
        }

        Log($"Stress test start: {rounds} rounds, accounts: {string.Join(", ", cfg.Accounts.Select(a => a.Name))} (WLAN reset: off -> immediately on)");
        int ok = 0, fail = 0;
        var sw = System.Diagnostics.Stopwatch.StartNew();

        for (int i = 0; i < rounds; i++)
        {
            var acct = cfg.Accounts[i % cfg.Accounts.Count];
            var rsw = System.Diagnostics.Stopwatch.StartNew();
            Log($"--- round {i + 1}/{rounds}: target={acct.Name} ---");
            try
            {
                var code = await StressRoundAsync(cfg, acct, Log);
                if (code == 0) { ok++; Log($"round {i + 1}: OK ({rsw.ElapsedMilliseconds} ms)"); }
                else { fail++; Log($"round {i + 1}: FAIL ({rsw.ElapsedMilliseconds} ms)"); }
            }
            catch (Exception ex) { fail++; Log($"round {i + 1}: EXCEPTION {ex.Message}"); }
            await Task.Delay(500);
        }

        Log($"DONE: rounds={rounds} OK={ok} FAIL={fail} elapsed={sw.Elapsed:hh\\:mm\\:ss}");
        return fail == 0 ? 0 : 1;
    }

    /// <summary>One stress round: WLAN radio off -> immediately on -> connect -> logout -> login -> verify online account.</summary>
    private static async Task<int> StressRoundAsync(AppConfig cfg, Account acct, Action<string> log)
    {
        // WLAN off -> immediately on
        var offOk = await SetRadioWithElevationAsync(false, cfg);
        log($"  wlan off: {(offOk ? "OK" : "FAIL")}");
        var onOk = await SetRadioWithElevationAsync(true, cfg);
        log($"  wlan on: {(onOk ? "OK" : "FAIL")}");
        await Task.Delay(1000);
        await Wlan.ConnectAndWaitAsync(cfg.WlanProfile, 25);
        await Task.Delay(500);

        if (!await InExpectedEnvAsync(cfg)) { log("  env check FAIL (not on GXU-WLAN)"); return 1; }

        var client = await MakeClientAsync(cfg);
        if (string.IsNullOrEmpty(client.BindIp)) { log("  no IP after connect"); return 1; }

        var isp = Isp.Resolve(acct.Isp);
        var st = await client.OnlineList();
        if (st.Online)
        {
            var lo = await client.Logout();
            log($"  logout: {(lo.Ok ? "OK" : "FAIL")} - {lo.Message}");
            await Task.Delay(600);
        }
        else log("  logout: (was offline)");

        var r = await client.Login(acct.Username, acct.Password, isp.Suffix);
        log($"  login {acct.Username}{(isp.Suffix)}: {(r.Ok ? "OK" : "FAIL")} - {r.Message}");
        if (!r.Ok) return 1;
        await Task.Delay(600);

        var st2 = await client.OnlineList();
        var cur = CurrentOnlineAccount(st2);
        var want = acct.Username + isp.Suffix;
        if (string.Equals(cur, want, StringComparison.OrdinalIgnoreCase)) return 0;
        log($"  verify FAIL: online={cur} want={want}");
        return 1;
    }

    // ---------------- hotspot (personal hotspot force on/off) ----------------

    private static async Task<int> HotspotCmdAsync(AppConfig cfg, string[] args)
    {
        var sub = args.Length > 0 ? args[0].ToLowerInvariant() : "status";
        if (sub == "status")
        {
            var on = cfg.Auto.ForceHotspot;
            Console.WriteLine($"Hotspot state: {Hotspot.State()} | Force-hotspot: {(on ? "ON (kept on while auto switch runs)" : "OFF (normal)")} | Auto switch: {(cfg.Auto.Enabled ? "ENABLED" : "DISABLED")}");
            return 0;
        }
        if (sub == "on" || sub == "off")
        {
            var wantOn = sub == "on";
            cfg.Auto.ForceHotspot = wantOn;
            ConfigStore.Save(cfg);
            if (wantOn)
            {
                if (cfg.Auto.Enabled)
                {
                    // auto switch is running: enforce the hotspot now; the daemon will keep it on
                    var ok = await Hotspot.StartAsync();
                    Console.WriteLine($"Force hotspot ENABLED. Hotspot now: {Hotspot.State()} (start {(ok ? "OK" : "FAIL")})");
                }
                else
                {
                    // auto switch is not running: the setting is kept for when it runs (foreground or boot task)
                    Console.WriteLine("Force hotspot ENABLED (saved). Auto switch is DISABLED; hotspot will be kept ON when auto switch runs (including at boot via the boot task).");
                }
            }
            else
            {
                // If the CLI is in the same session as the hotspot, release it immediately so
                // 'hotspot off' takes effect now. When the auto switch runs as the SYSTEM boot
                // task (different session) StopAsync may fail; the daemon then releases the
                // hotspot on its next round because ForceHotspot=false in config.
                var ok = await Hotspot.StopAsync();
                if (!ok && cfg.Auto.Enabled)
                    Console.WriteLine($"Force hotspot DISABLED. Hotspot now: {Hotspot.State()} (release pending: auto switch daemon will turn it off on its next round)");
                else
                    Console.WriteLine($"Force hotspot DISABLED. Hotspot now: {Hotspot.State()} (normal system control)");
            }
            return 0;
        }
        Console.WriteLine("Usage: hotspot status | hotspot on | hotspot off");
        return 1;
    }

    private static async Task HotspotMenuAsync(AppConfig cfg)
    {
        while (true)
        {
            Console.WriteLine();
            Console.WriteLine("=== PERSONAL HOTSPOT (part of auto switch) ===");
            Console.WriteLine($"  Hotspot state: {Hotspot.State()} | Auto switch: {(cfg.Auto.Enabled ? "ENABLED" : "DISABLED")}");
            Console.WriteLine($"  Force-hotspot: {(cfg.Auto.ForceHotspot ? "ON  (kept on while auto switch runs, including boot)" : "OFF (normal)")}");
            Console.WriteLine(" 1) Force hotspot ON  (kept on while auto switch runs)");
            Console.WriteLine(" 2) Force hotspot OFF (normal: stop forcing, hotspot off)");
            Console.WriteLine(" 0) Back");
            Console.Write("> ");
            var c = Console.ReadLine()?.Trim();
            if (c == "1") await HotspotCmdAsync(cfg, new[] { "on" });
            else if (c == "2") await HotspotCmdAsync(cfg, new[] { "off" });
            else if (c == "0" || string.IsNullOrEmpty(c)) return;
        }
    }

    // ---------------- auto switch ----------------

    private static string CurrentOnlineAccount(OnlineStatus st)
    {
        if (!st.Online || st.Sessions.Count == 0) return "";
        // prefer non-residue session
        var s = st.Sessions.FirstOrDefault(x => !x.IsPerceive && !x.IsRadius) ?? st.Sessions[0];
        return s.Account;
    }

    private const string TaskName = "DrcomAutoSwitch";

    /// <summary>Task XML: run as SYSTEM at boot (no logon needed), hidden, auto restart on failure.</summary>
    private static string BuildTaskXml(string exe, string configPath)
    {
        var args = "--config \"" + configPath + "\" --auto-run";
        var sb = new StringBuilder();
        sb.Append("<?xml version=\"1.0\" encoding=\"UTF-16\"?>\n");
        sb.Append("<Task version=\"1.2\" xmlns=\"http://schemas.microsoft.com/windows/2004/02/mit/task\">\n");
        sb.Append("  <RegistrationInfo><Description>Drcom campus network auto switch</Description></RegistrationInfo>\n");
        sb.Append("  <Triggers><BootTrigger><Enabled>true</Enabled></BootTrigger></Triggers>\n");
        sb.Append("  <Principals><Principal id=\"Author\"><UserId>S-1-5-18</UserId><RunLevel>HighestAvailable</RunLevel></Principal></Principals>\n");
        sb.Append("  <Settings>\n");
        sb.Append("    <Hidden>true</Hidden>\n");
        sb.Append("    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>\n");
        sb.Append("    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>\n");
        sb.Append("    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>\n");
        sb.Append("    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>\n");
        sb.Append("    <RestartOnFailure><Interval>PT1M</Interval><Count>999</Count></RestartOnFailure>\n");
        sb.Append("    <StartWhenAvailable>true</StartWhenAvailable>\n");
        sb.Append("  </Settings>\n");
        sb.Append("  <Actions Context=\"Author\">\n");
        sb.Append("    <Exec><Command>\"" + exe + "\"</Command><Arguments>" + args.Replace("&", "&amp;").Replace("<", "&lt;") + "</Arguments></Exec>\n");
        sb.Append("  </Actions>\n");
        sb.Append("</Task>");
        return sb.ToString();
    }

    private static int InstallAutoTask(AppConfig cfg)
    {
        var exe = Environment.ProcessPath ?? System.Diagnostics.Process.GetCurrentProcess().MainModule!.FileName!;
        var xmlPath = System.IO.Path.Combine(System.IO.Path.GetTempPath(), "drcom_auto_task.xml");
        System.IO.File.WriteAllText(xmlPath, BuildTaskXml(exe, ConfigStore.Path), System.Text.Encoding.Unicode);

        var cmd = $"schtasks /create /tn {TaskName} /xml \"{xmlPath}\" /f";
        try
        {
            if (!Elevation.IsAdmin())
            {
                var code = Elevation.RunElevated(cmd, shell: true);
                Console.WriteLine(code == 0 ? $"Boot task '{TaskName}' installed (at boot as SYSTEM; no logon needed)." : "Install failed (UAC declined?).");
                return code == 0 ? 0 : 1;
            }
            var psi = new System.Diagnostics.ProcessStartInfo("cmd.exe", $"/c {cmd}")
            { UseShellExecute = false, RedirectStandardOutput = true, RedirectStandardError = true, CreateNoWindow = true,
              StandardOutputEncoding = System.Text.Encoding.GetEncoding("gbk") };
            using var p = System.Diagnostics.Process.Start(psi)!;
            var output = p.StandardOutput.ReadToEnd() + p.StandardError.ReadToEnd();
            p.WaitForExit(15000);
            Console.WriteLine(output.Trim());
            return p.ExitCode == 0 ? 0 : 1;
        }
        catch (Exception ex) { Console.WriteLine("Install failed: " + ex.Message); return 1; }
    }

    private static int UninstallAutoTask()
    {
        var cmd = $"schtasks /delete /tn {TaskName} /f";
        try
        {
            if (!Elevation.IsAdmin())
            {
                var code = Elevation.RunElevated(cmd, shell: true);
                Console.WriteLine(code == 0 ? $"Boot task '{TaskName}' removed." : "Uninstall failed.");
                return code == 0 ? 0 : 1;
            }
            var psi = new System.Diagnostics.ProcessStartInfo("cmd.exe", $"/c {cmd}")
            { UseShellExecute = false, RedirectStandardOutput = true, RedirectStandardError = true, CreateNoWindow = true,
              StandardOutputEncoding = System.Text.Encoding.GetEncoding("gbk") };
            using var p = System.Diagnostics.Process.Start(psi)!;
            var output = p.StandardOutput.ReadToEnd() + p.StandardError.ReadToEnd();
            p.WaitForExit(15000);
            Console.WriteLine(output.Trim());
            return p.ExitCode == 0 ? 0 : 1;
        }
        catch (Exception ex) { Console.WriteLine("Uninstall failed: " + ex.Message); return 1; }
    }

    /// <summary>Start/stop the auto switch (3/4):
    /// 3 = config Enabled=true + START auto switch daemon now (system service session if boot task exists; otherwise this process's session)
    /// 4 = config Enabled=false + STOP running auto switch daemon (and release a forced hotspot back to normal)
    /// (boot task install/remove is 5/6, independent; ForceHotspot runs together with the auto switch:
    ///  the boot task runs the same daemon, so when ForceHotspot=true the hotspot is turned on at boot too)</summary>
    private static async Task<int> SetAutoEnabledAsync(AppConfig cfg, bool enabled)
    {
        cfg.Auto.Enabled = enabled;
        ConfigStore.Save(cfg);
        Console.WriteLine($"Auto switch {(enabled ? "ENABLED" : "DISABLED")}.");
        if (enabled)
        {
            if (TaskExists())
            {
                Console.WriteLine("Starting auto switch daemon (SYSTEM) ...");
                var code = RunAutoTask();
                if (code == 0)
                {
                    // the daemon may need a moment to start; report the hotspot state it will manage
                    Console.WriteLine($"Auto switch daemon started. Force-hotspot: {(cfg.Auto.ForceHotspot ? "ON" : "OFF")}");
                }
                return code;
            }
            // no boot task installed -> start foreground daemon in this session (runs until Ctrl+C or Disable)
            Console.WriteLine("Boot task not installed; starting auto switch in this session (Ctrl+C to stop) ...");
            var t = AutoRunAsync(cfg);
            return await t;
        }
        else
        {
            Console.WriteLine("Stopping auto switch daemon ...");
            StopAutoDaemons();
            if (cfg.Auto.ForceHotspot)
            {
                // auto switch is no longer forcing the hotspot: return to normal (off)
                var ok = await Hotspot.StopAsync();
                Console.WriteLine($"Hotspot released: {Hotspot.State()} (stop {(ok ? "OK" : "FAIL")}, normal system control)");
            }
            return 0;
        }
    }

    private static bool TaskExists()
    {
        try
        {
            var psi = new System.Diagnostics.ProcessStartInfo("cmd.exe", $"/c schtasks /query /tn {TaskName} >nul 2>&1")
            { UseShellExecute = false, CreateNoWindow = true, RedirectStandardOutput = true, RedirectStandardError = true };
            using var p = System.Diagnostics.Process.Start(psi)!;
            p.WaitForExit(5000);
            return p.ExitCode == 0;
        }
        catch { return false; }
    }

    private static int RunAutoTask()
    {
        var cmd = $"schtasks /run /tn {TaskName}";
        try
        {
            if (!Elevation.IsAdmin())
            {
                var code = Elevation.RunElevated(cmd, shell: true);
                Console.WriteLine(code == 0 ? "Auto switch daemon started." : "Start failed (UAC declined?).");
                return code == 0 ? 0 : 1;
            }
            var psi = new System.Diagnostics.ProcessStartInfo("cmd.exe", $"/c {cmd}")
            { UseShellExecute = false, RedirectStandardOutput = true, RedirectStandardError = true, CreateNoWindow = true };
            using var p = System.Diagnostics.Process.Start(psi)!;
            var output = p.StandardOutput.ReadToEnd() + p.StandardError.ReadToEnd();
            p.WaitForExit(15000);
            Console.WriteLine(output.Trim());
            return p.ExitCode == 0 ? 0 : 1;
        }
        catch (Exception ex) { Console.WriteLine("Start failed: " + ex.Message); return 1; }
    }

    /// <summary>Terminate drcom --auto-run processes (the enabled flag also makes them exit by themselves).</summary>
    private static void StopAutoDaemons()
    {
        try
        {
            var script = """
Get-CimInstance Win32_Process -Filter "Name='drcom.exe'" | Where-Object { $_.CommandLine -like '*--auto-run*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
""";
            var psi = new System.Diagnostics.ProcessStartInfo("powershell.exe", "-NoProfile -Command " + script)
            { UseShellExecute = false, RedirectStandardOutput = true, RedirectStandardError = true, CreateNoWindow = true };
            using var p = System.Diagnostics.Process.Start(psi)!;
            p.StandardOutput.ReadToEnd();
            p.WaitForExit(15000);
        }
        catch { }
    }

    private static async Task<int> AutoCmdAsync(AppConfig cfg, string[] args)
    {
        var sub = args.Length > 0 ? args[0].ToLowerInvariant() : "show";
        if (sub == "show" || sub == "status")
        {
            Console.WriteLine("=== AUTO SWITCH ===");
            Console.WriteLine($"  Enabled: {(cfg.Auto.Enabled ? "YES" : "NO")}");
            Console.WriteLine("  " + AutoSwitch.Describe(cfg, DateTime.Now));
            return 0;
        }
        if (sub == "set")
        {
            // auto set <dayStart> <dayEnd> <dayAccount> <nightAccount> [intervalSec]
            if (args.Length >= 5)
            {
                cfg.Auto.DayStart = args[1];
                cfg.Auto.DayEnd = args[2];
                cfg.Auto.DayAccount = args[3];
                cfg.Auto.NightAccount = args[4];
                if (args.Length >= 6 && int.TryParse(args[5], out var iv) && iv >= 5) cfg.Auto.IntervalSec = iv;
                if (args.Length >= 7 && int.TryParse(args[6], out var rs) && rs >= 0) cfg.Auto.WlanResetSec = rs;
                ConfigStore.Save(cfg);
                Console.WriteLine("Saved. " + AutoSwitch.Describe(cfg, DateTime.Now));
                return 0;
            }
            Console.WriteLine("Usage: auto set <dayStart> <dayEnd> <dayAccount> <nightAccount> [intervalSec] [wlanResetSec]");
            Console.WriteLine("Example: auto set 06:30 23:30 campus1 cmcc1 30");
            return 1;
        }
        if (sub == "on" || sub == "off")
        {
            return await SetAutoEnabledAsync(cfg, sub == "on");
        }
        if (sub == "run")
        {
            return await AutoRunAsync(cfg);
        }
        if (sub == "install")
        {
            return InstallAutoTask(cfg);
        }
        if (sub == "uninstall")
        {
            return UninstallAutoTask();
        }
        Console.WriteLine("Usage: auto show | on | off | set <dayStart> <dayEnd> <dayAccount> <nightAccount> [intervalSec] | run | install | uninstall");
        return 1;
    }

    /// <summary>Start the auto switch daemon in the background (non-blocking, detached process).
    /// Returns the PID. The daemon itself exits when config Enabled=false.</summary>
    private static int StartAutoDetached()
    {
        var exe = Environment.ProcessPath ?? System.Diagnostics.Process.GetCurrentProcess().MainModule!.FileName!;
        var psi = new System.Diagnostics.ProcessStartInfo(exe, $"--config \"{ConfigStore.Path}\" --auto-run")
        {
            UseShellExecute = false,
            CreateNoWindow = true,
            WindowStyle = System.Diagnostics.ProcessWindowStyle.Hidden,
            RedirectStandardOutput = false,
            RedirectStandardError = false,
        };
        using var p = System.Diagnostics.Process.Start(psi)!;
        return p.Id;
    }

    /// <summary>Hidden mode: run daemon detached and write its own log. (used by menu 2)</summary>
    private static int StartAutoBackgroundAndReport()
    {
        try
        {
            var pid = StartAutoDetached();
            Console.WriteLine($"Auto switch daemon started in background (PID {pid}). Window is not blocked.");
            Console.WriteLine("Use 4) Disable auto switch or 'drcom auto off' to stop it.");
            return pid;
        }
        catch (Exception ex) { Console.WriteLine("Start failed: " + ex.Message); return -1; }
    }

    private static async Task<int> AutoRunAsync(AppConfig cfg)
    {
        var auto = cfg.Auto;
        if (string.IsNullOrEmpty(auto.DayAccount) || string.IsNullOrEmpty(auto.NightAccount))
        {
            Console.WriteLine("Auto not configured. Use 'auto set <dayStart> <dayEnd> <dayAccount> <nightAccount>'.");
            return 1;
        }
        var interval = Math.Max(10, auto.IntervalSec);
        var dir = System.IO.Path.GetDirectoryName(ConfigStore.Path)!;
        var logFile = System.IO.Path.Combine(dir, "auto.log");
        void Log(string msg)
        {
            var line = $"[{DateTime.Now:yyyy-MM-dd HH:mm:ss}] {msg}";
            try { Console.WriteLine(line); } catch { } // no console when launched by the SYSTEM task
            try { System.IO.Directory.CreateDirectory(dir); System.IO.File.AppendAllText(logFile, line + Environment.NewLine); } catch { }
        }

        Log($"started: user={Environment.UserName} session={System.Diagnostics.Process.GetCurrentProcess().SessionId} config={ConfigStore.Path} enabled={auto.Enabled}");
        Log("Auto switch started. " + AutoSwitch.Describe(cfg, DateTime.Now));
        Log($"Poll interval: {interval}s. Press Ctrl+C to stop.");

        using var cts = new CancellationTokenSource();
        Console.CancelKeyPress += (_, e) => { e.Cancel = true; cts.Cancel(); Log("Stopping ..."); };

        // Tracks whether this daemon turned the hotspot on (ForceHotspot). When ForceHotspot is
        // turned off or the auto switch stops, the hotspot is released back to normal (off).
        bool hotspotForced = false;

        try
        {
            while (!cts.IsCancellationRequested)
            {
                try
                {
                    // Reload config from disk each round so that "Disable" (Enabled=false) takes effect
                    // even for an already-running background process (e.g. the SYSTEM boot task).
                    cfg = ConfigStore.Load();
                    if (!cfg.Auto.Enabled)
                    {
                        Log("Auto switch DISABLED (config Enabled=false) -> exiting.");
                        break;
                    }

                    // Force-hotspot: part of auto switch. While running (foreground daemon or the boot
                    // task daemon) keep the personal hotspot ON every round, even with no network.
                    // When ForceHotspot is off, release a hotspot this daemon forced so it is normal again.
                    if (cfg.Auto.ForceHotspot)
                    {
                        var was = Hotspot.State();
                        var ok = await Hotspot.EnforceAsync();
                        var now = Hotspot.State();
                        if (was != "On" && now == "On") Log($"Force-hotspot: hotspot turned ON (was {was})");
                        // The hotspot is owned by the auto switch while ForceHotspot is on (it may
                        // have been turned on by the CLI or already be on), so toggling ForceHotspot
                        // off / stopping the daemon releases it back to normal (off).
                        if (ok || now == "On") hotspotForced = true;
                    }
                    else if (hotspotForced)
                    {
                        // ForceHotspot was turned off in config while the daemon is running:
                        // return the hotspot to normal (off). If it is already off, just forget the flag.
                        if (Hotspot.State() == "On")
                        {
                            var was = Hotspot.State();
                            await Hotspot.StopAsync();
                            Log($"Force-hotspot OFF -> hotspot released (was {was}, now {Hotspot.State()})");
                        }
                        hotspotForced = false;
                    }

                    {
                    // if WLAN radio is off while auto is enabled -> turn it on and connect to GXU-WLAN
                    var wlanInfo = await Wlan.GetInfoAsync(cfg.WlanProfile);
                    if (!wlanInfo.RadioOn)
                    {
                        Log("WLAN radio is OFF -> turning on and connecting to " + cfg.WlanProfile + " ...");
                        var onOk = await SetRadioWithElevationAsync(true, cfg);
                        Log($"  wlan on: {(onOk ? "OK" : "FAIL")}");
                        await Task.Delay(2000);
                        await Wlan.ConnectAndWaitAsync(cfg.WlanProfile, 25);
                        wlanInfo = await Wlan.GetInfoAsync(cfg.WlanProfile);
                    }

                    // Not properly on GXU-WLAN with a valid IP -> WLAN reset (off -> 3s -> on) + rescan + connect
                    var onGxu = wlanInfo.Connected
                                && string.Equals(wlanInfo.Ssid, cfg.WlanProfile, StringComparison.Ordinal)
                                && !string.IsNullOrEmpty(wlanInfo.IpAddress)
                                && wlanInfo.IpAddress.StartsWith("10.");
                    if (wlanInfo.RadioOn && !onGxu)
                    {
                        var visible = Wlan.ScanSsid().Any(x => string.Equals(x, cfg.WlanProfile, StringComparison.Ordinal));
                        if (visible)
                        {
                            Log($"{cfg.WlanProfile} visible but not properly connected (adapter={wlanInfo.Status}, ssid={(string.IsNullOrEmpty(wlanInfo.Ssid) ? "-" : wlanInfo.Ssid)}, ip={(string.IsNullOrEmpty(wlanInfo.IpAddress) ? "-" : wlanInfo.IpAddress)}) -> WLAN reset & reconnect ...");
                            var offOk = await SetRadioWithElevationAsync(false, cfg);
                            Log($"  wlan off: {(offOk ? "OK" : "FAIL")}");
                            await Task.Delay(Math.Max(0, cfg.Auto.WlanResetSec) * 1000);
                            var onOk = await SetRadioWithElevationAsync(true, cfg);
                            Log($"  wlan on: {(onOk ? "OK" : "FAIL")}");
                            await Task.Delay(1500);
                            // rescan & connect until we get a valid 10.x IP
                            await Wlan.ConnectAndWaitAsync(cfg.WlanProfile, 25);
                        }
                        // else: GXU-WLAN not scannable -> stay silent, do nothing
                    }

                    if (!await InExpectedEnvAsync(cfg))
                    {
                        // not on GXU-WLAN (or SSID not scannable): do NOTHING, stay silent
                    }
                    else
                    {
                    var target = AutoSwitch.TargetAccount(cfg, DateTime.Now);
                    if (target != null)
                    {
                        var client = await MakeClientWithRecoveryAsync(cfg);
                        if (!string.IsNullOrEmpty(client.BindIp))
                        {
                            var st = await client.OnlineList();
                            var cur = CurrentOnlineAccount(st);
                            var isp = Isp.Resolve(target.Isp);
                            var want = target.Username + isp.Suffix;
                            var netOk = await Connectivity.IsInternetAvailableAsync(client.BindIp);

                            if (string.Equals(cur, want, StringComparison.OrdinalIgnoreCase) && netOk)
                            {
                                // on target account and internet works: nothing to do
                            }
                            else if (string.Equals(cur, want, StringComparison.OrdinalIgnoreCase) && !netOk)
                            {
                                Log($"Account {target.Name} is online but NO internet -> re-login (with WLAN reset) ...");
                                var code = await SwitchCoreAsync(cfg, target, log: Log, doWlanReset: true, wlanOffWaitSec: cfg.Auto.WlanResetSec);
                                Log(code == 0 ? "Re-login OK" : "Re-login FAILED");
                            }
                            else
                            {
                                Log($"Switching to {target.Name} ({want}); current: {(cur == "" ? "(offline)" : cur)}; internet: {(netOk ? "OK" : "DOWN")}");
                                var code = await SwitchCoreAsync(cfg, target, log: Log, doWlanReset: true, wlanOffWaitSec: cfg.Auto.WlanResetSec);
                                Log(code == 0 ? $"Switch OK -> {target.Name}" : $"Switch FAILED -> {target.Name}");
                            }
                        }
                    }
                    }
                    }
                }
                catch (Exception ex) { Log("Error: " + ex.Message); }

                try { await Task.Delay(interval * 1000, cts.Token); } catch (OperationCanceledException) { break; }
            }
        }
        catch (Exception ex) { Log("Fatal: " + ex.Message); }
        // Auto switch stopped: release a hotspot that we forced, back to normal.
        if (hotspotForced)
        {
            try
            {
                var was = Hotspot.State();
                await Hotspot.StopAsync();
                Log($"Force-hotspot released on exit (was {was}, now {Hotspot.State()})");
            }
            catch { }
        }
        Log("Auto switch stopped.");
        return 0;
    }

    /// <summary>Full switch/resilience flow:
    /// logout retries until success -> login retries -> after 2 consecutive login failures: WLAN off/on + login.</summary>
    private static async Task<int> SwitchCoreAsync(AppConfig cfg, Account acct, Action<string>? log = null, bool doWlanReset = false, int wlanOffWaitSec = 0)
    {
        void P(string m) { if (log != null) log(m); else Console.WriteLine(m); }
        var isp = Isp.Resolve(acct.Isp);

        // 0) WLAN reset: radio off -> wait N sec -> radio on -> connect -> wait for IP
        if (doWlanReset)
        {
            P($"WLAN reset: off -> wait {wlanOffWaitSec}s -> on ...");
            var offOk = await SetRadioWithElevationAsync(false, cfg);
            P($"  wlan off: {(offOk ? "OK" : "FAIL")}");
            if (wlanOffWaitSec > 0) await Task.Delay(wlanOffWaitSec * 1000);
            var onOk = await SetRadioWithElevationAsync(true, cfg);
            P($"  wlan on: {(onOk ? "OK" : "FAIL")}");
            await Task.Delay(1500);
            await Wlan.ConnectAndWaitAsync(cfg.WlanProfile, 25);
            await Task.Delay(800);
            if (!await InExpectedEnvAsync(cfg)) { P("  not in GXU-WLAN environment after reset."); return 1; }
        }

        async Task<bool> LoginOnceAsync(PortalClient c)
        {
            P($"Logging in as {acct.Username} ({isp.Name}) ...");
            var r = await c.Login(acct.Username, acct.Password, isp.Suffix);
            P($"  result: {(r.Ok ? "OK" : "FAIL")} - {r.Message}");
            return r.Ok;
        }

        // 1) logout: retry until we are offline (max 8 attempts, backoff 1.5s..3s)
        var client = await MakeClientWithRecoveryAsync(cfg);
        if (string.IsNullOrEmpty(client.BindIp)) { P("WLAN not connected / no IP."); return 1; }
        var st = await client.OnlineList();
        if (st.Online)
        {
            P("Logging out current session ...");
            for (int attempt = 1; attempt <= 8; attempt++)
            {
                var lo = await client.Logout();
                P($"  logout attempt {attempt}: {(lo.Ok ? "OK" : "FAIL")} - {lo.Message}");
                await Task.Delay(1500);
                st = await client.OnlineList();
                if (!st.Online) break;
                await Task.Delay(1500);
            }
            if (st.Online) P("  (old session residue detected, continuing to login)");
        }
        await Task.Delay(1000);

        // 2) login: up to 2 attempts; if both fail -> toggle WLAN and retry
        bool loggedIn = false;
        for (int attempt = 1; attempt <= 2 && !loggedIn; attempt++)
        {
            if (attempt > 1) await Task.Delay(2000);
            loggedIn = await LoginOnceAsync(client);
        }

        // 3) after 2 consecutive failures -> cycle WLAN radio off/on and login again
        if (!loggedIn)
        {
            P("Login failed twice -> cycling WLAN radio off/on ...");
            var offOk = await SetRadioWithElevationAsync(false, cfg);
            P($"  wlan off: {(offOk ? "OK" : "FAIL")}");
            await Task.Delay(2000);
            var onOk = await SetRadioWithElevationAsync(true, cfg);
            P($"  wlan on: {(onOk ? "OK" : "FAIL")}");
            await Task.Delay(2000);
            await Wlan.ConnectAndWaitAsync(cfg.WlanProfile, 25);
            await Task.Delay(2000);

            client = await MakeClientWithRecoveryAsync(cfg);
            if (string.IsNullOrEmpty(client.BindIp)) { P("WLAN still not connected after radio cycle."); return 1; }
            loggedIn = await LoginOnceAsync(client);
        }

        return loggedIn ? 0 : 1;
    }

    private static async Task<bool> SetRadioWithElevationAsync(bool on, AppConfig cfg)
    {
        bool ok;
        if (Elevation.IsAdmin()) ok = await Wlan.SetRadioAsync(on);
        else ok = Elevation.RunElevated($"--wlan-radio {(on ? "on" : "off")}") == 0;
        return ok;
    }

    // ---------------- interactive menu ----------------

    private static async Task AccountMenuAsync(AppConfig cfg)
    {
        while (true)
        {
            Console.WriteLine();
            Console.WriteLine("=== ACCOUNTS ===");
            if (cfg.Accounts.Count == 0) Console.WriteLine("  (none)");
            else
                for (int i = 0; i < cfg.Accounts.Count; i++)
                {
                    var a = cfg.Accounts[i];
                    var mark = a.Name == cfg.DefaultAccount ? " *" : "";
                    Console.WriteLine($"  {i + 1}) {a.Name} | {a.Username} | {Isp.Resolve(a.Isp).Name}{mark}");
                }
            Console.WriteLine(" a) Add   r) Remove   d) Set default   0) Back");
            Console.Write("> ");
            var c = Console.ReadLine()?.Trim().ToLowerInvariant();
            if (c == "a") { await AccountCmdAsync(cfg, new[] { "add" }); }
            else if (c == "r")
            {
                Console.Write("Name to remove: ");
                var n = Console.ReadLine()?.Trim() ?? "";
                await AccountCmdAsync(cfg, new[] { "rm", n });
            }
            else if (c == "d")
            {
                Console.Write("Name to set default: ");
                var n = Console.ReadLine()?.Trim() ?? "";
                var acc = cfg.Accounts.FirstOrDefault(a => a.Name.Equals(n, StringComparison.OrdinalIgnoreCase));
                if (acc != null) { cfg.DefaultAccount = acc.Name; ConfigStore.Save(cfg); Console.WriteLine("Default set: " + acc.Name); }
                else Console.WriteLine("Not found.");
            }
            else if (c == "0" || string.IsNullOrEmpty(c)) return;
        }
    }

    private static async Task AutoMenuAsync(AppConfig cfg)
    {
        while (true)
        {
            Console.WriteLine();
            Console.WriteLine("=== AUTO SWITCH ===");
            Console.WriteLine($"  Status: {(cfg.Auto.Enabled ? "ENABLED" : "DISABLED")}");
            Console.WriteLine($"  Hotspot: {Hotspot.State()} | Force-hotspot: {(cfg.Auto.ForceHotspot ? "ON (kept on while auto switch runs)" : "OFF (normal)")}");
            Console.WriteLine("  " + AutoSwitch.Describe(cfg, DateTime.Now));
            Console.WriteLine(" 1) Configure (day window / accounts)");
            Console.WriteLine(" 2) Start auto switch (background, non-blocking)");
            Console.WriteLine(" 3) Enable auto switch (start now)");
            Console.WriteLine(" 4) Disable auto switch (stop now)");
            Console.WriteLine(" 5) Install boot task (run on boot, no logon)");
            Console.WriteLine(" 6) Uninstall boot task");
            Console.WriteLine(" 7) Personal hotspot (force on/off)");
            Console.WriteLine(" 0) Back");
            Console.Write("> ");
            var c = Console.ReadLine()?.Trim();
            if (c == "1")
            {
                Console.Write($"Day start [{cfg.Auto.DayStart}]: "); var ds = Console.ReadLine()?.Trim(); if (!string.IsNullOrEmpty(ds)) cfg.Auto.DayStart = ds;
                Console.Write($"Day end [{cfg.Auto.DayEnd}]: "); var de = Console.ReadLine()?.Trim(); if (!string.IsNullOrEmpty(de)) cfg.Auto.DayEnd = de;
                Console.Write($"Day account [{cfg.Auto.DayAccount}]: "); var da = Console.ReadLine()?.Trim(); if (!string.IsNullOrEmpty(da)) cfg.Auto.DayAccount = da;
                Console.Write($"Night account [{cfg.Auto.NightAccount}]: "); var na = Console.ReadLine()?.Trim(); if (!string.IsNullOrEmpty(na)) cfg.Auto.NightAccount = na;
                Console.Write($"Interval seconds [{cfg.Auto.IntervalSec}]: "); var iv = Console.ReadLine()?.Trim(); if (int.TryParse(iv, out var n) && n >= 5) cfg.Auto.IntervalSec = n;
                Console.Write($"WLAN reset seconds (off then wait then on) [{cfg.Auto.WlanResetSec}]: "); var rs = Console.ReadLine()?.Trim(); if (int.TryParse(rs, out var rn) && rn >= 0) cfg.Auto.WlanResetSec = rn;
                ConfigStore.Save(cfg);
                Console.WriteLine("Saved.");
            }
            else if (c == "2")
            {
                cfg.Auto.Enabled = true; ConfigStore.Save(cfg);
                StartAutoBackgroundAndReport();
            }
            else if (c == "3") { await SetAutoEnabledAsync(cfg, true); }
            else if (c == "4") { await SetAutoEnabledAsync(cfg, false); }
            else if (c == "5") { InstallAutoTask(cfg); }
            else if (c == "6") { UninstallAutoTask(); }
            else if (c == "7") { await HotspotMenuAsync(cfg); }
            else if (c == "0" || string.IsNullOrEmpty(c)) return;
        }
    }

    private static async Task<int> MenuAsync(AppConfig cfg)
    {
        while (true)
        {
            Console.WriteLine();
            var info = await Wlan.GetInfoAsync(cfg.WlanProfile);
            Console.WriteLine("=== Drcom Campus Network Manager ===");
            Console.WriteLine($"WLAN: {(info.RadioOn ? "On" : "Off")} | Adapter: {info.Status} | SSID: {info.Ssid} | IP: {info.IpAddress}");
            Console.WriteLine(" 1) Status");
            Console.WriteLine(" 2) Login");
            Console.WriteLine(" 3) Logout");
            Console.WriteLine(" 4) Switch account");
            Console.WriteLine(" 5) WLAN on/off");
            Console.WriteLine(" 6) Accounts");
            Console.WriteLine(" 7) Auto switch (schedule; includes personal hotspot)");
            Console.WriteLine(" 0) Exit");
            Console.Write("> ");
            var choice = Console.ReadLine()?.Trim();
            switch (choice)
            {
                case "1": await StatusAsync(cfg); break;
                case "2":
                    {
                        var acct = PickAccount(cfg, null);
                        if (acct == null) { Console.WriteLine("No account. Add one in Accounts."); break; }
                        await DoLoginAsync(cfg, acct);
                        break;
                    }
                case "3": await LogoutCmdAsync(cfg); break;
                case "4":
                    {
                        if (cfg.Accounts.Count == 0) { Console.WriteLine("No accounts."); break; }
                        for (int i = 0; i < cfg.Accounts.Count; i++)
                            Console.WriteLine($" {i + 1}) {cfg.Accounts[i].Name} ({cfg.Accounts[i].Username}, {Isp.Resolve(cfg.Accounts[i].Isp).Name})");
                        Console.Write("Select: ");
                        if (int.TryParse(Console.ReadLine(), out var idx) && idx >= 1 && idx <= cfg.Accounts.Count)
                            await SwitchCmdAsync(cfg, new[] { cfg.Accounts[idx - 1].Name });
                        break;
                    }
                case "5":
                    Console.Write("WLAN on or off? (on/off): ");
                    var v = Console.ReadLine()?.Trim() ?? "";
                    if (v == "on" || v == "off") await WlanCmdAsync(cfg, new[] { v });
                    break;
                case "6": await AccountMenuAsync(cfg); break;
                case "7": await AutoMenuAsync(cfg); break;
                case "0": return 0;
                default: break;
            }
        }
    }
}
