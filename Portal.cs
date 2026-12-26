using System.Net;
using System.Net.Sockets;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using System.Text.RegularExpressions;

namespace DrcomCli;

public record LoginResult(bool Ok, string Message, string Raw);
public record LogoutResult(bool Ok, string Message, string Raw);
public record OnlineSession(string Account, string OnlineTime, int TimeLong, long UpBytes, long DownBytes, string Mac, string NasIp, bool IsPerceive = false, bool IsRadius = false, bool IsBindMac = false);
public record AccountStatus(int TimeMin, long FlowKb, long FeeRaw, bool HasBalance, string Uid, string Name, int IspId, string Stime, string Etime);
public record OnlineStatus(bool Online, List<OnlineSession> Sessions);

public class PortalClient
{
    private const string AesKey = "5c1d5ad4dea0e8dd";
    private const string JsVersion = "4.2.1";
    private static readonly Random Rng = new();

    public string PortalIp { get; set; } = "172.17.0.2";
    public int HttpPort { get; set; } = 801;
    public string BindIp { get; set; } = "";

    private static string Rand() => Rng.Next(500, 10500).ToString();

    public static string AesEncrypt(string plain)
    {
        using var aes = Aes.Create();
        aes.Key = Encoding.UTF8.GetBytes(AesKey);
        aes.Mode = CipherMode.ECB;
        aes.Padding = PaddingMode.PKCS7;
        using var enc = aes.CreateEncryptor();
        var data = Encoding.UTF8.GetBytes(plain);
        return Convert.ToBase64String(enc.TransformFinalBlock(data, 0, data.Length));
    }

    private HttpClient MakeHttp()
    {
        var handler = new SocketsHttpHandler { UseProxy = false, AllowAutoRedirect = true };
        var bind = BindIp;
        if (!string.IsNullOrEmpty(bind))
        {
            handler.ConnectCallback = async (ctx, ct) =>
            {
                var socket = new Socket(AddressFamily.InterNetwork, SocketType.Stream, ProtocolType.Tcp);
                socket.Bind(new IPEndPoint(IPAddress.Parse(bind), 0));
                try { await socket.ConnectAsync(ctx.DnsEndPoint, ct); return new NetworkStream(socket, ownsSocket: true); }
                catch { socket.Dispose(); throw; }
            };
        }
        var http = new HttpClient(handler) { Timeout = TimeSpan.FromSeconds(10) };
        http.DefaultRequestHeaders.UserAgent.ParseAdd("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36");
        return http;
    }

    private static string? ExtractJson(string body)
    {
        var m = Regex.Match(body, @"^\s*\w+\((.*)\)\s*;?\s*$", RegexOptions.Singleline);
        return m.Success ? m.Groups[1].Value : body.Trim();
    }

    private static string DecodeBytes(byte[] bytes, string? contentType)
    {
        var cs = "";
        if (!string.IsNullOrEmpty(contentType))
        {
            var m = Regex.Match(contentType, @"charset=([^;\s]+)", RegexOptions.IgnoreCase);
            if (m.Success) cs = m.Groups[1].Value.Trim('"');
        }
        Encoding enc;
        try
        {
            if (!string.IsNullOrEmpty(cs))
            {
                var norm = cs.ToLowerInvariant();
                if (norm == "gbk" || norm == "gb2312" || norm == "gb18030") norm = "gb18030";
                if (norm == "utf-8" || norm == "utf8") norm = "utf-8";
                enc = Encoding.GetEncoding(norm);
            }
            else enc = Encoding.UTF8;
        }
        catch
        {
            try { enc = Encoding.GetEncoding("gb18030"); } catch { enc = Encoding.UTF8; }
        }
        return enc.GetString(bytes);
    }

    private async Task<string?> GetStringRaw(string url)
    {
        using var http = MakeHttp();
        using var resp = await http.GetAsync(url);
        resp.EnsureSuccessStatusCode();
        var bytes = await resp.Content.ReadAsByteArrayAsync();
        return DecodeBytes(bytes, resp.Content.Headers.ContentType?.ToString());
    }

    private async Task<JsonDocument?> GetJsonp(string url, int retries = 0)
    {
        for (int attempt = 0; ; attempt++)
        {
            try
            {
                var body = await GetStringRaw(url);
                var json = ExtractJson(body ?? "");
                if (json == null) return null;
                try { return JsonDocument.Parse(json); }
                catch { return null; }
            }
            catch (Exception) when (attempt < retries && !string.IsNullOrEmpty(BindIp))
            {
                await Task.Delay(1500 * (attempt + 1));
            }
        }
    }

    /// <summary>Quick TCP reachability check of the portal HTTP port.</summary>
    public async Task<bool> PortalReachable(int timeoutMs = 3000)
    {
        try
        {
            using var socket = new Socket(AddressFamily.InterNetwork, SocketType.Stream, ProtocolType.Tcp);
            if (!string.IsNullOrEmpty(BindIp))
                socket.Bind(new IPEndPoint(IPAddress.Parse(BindIp), 0));
            var task = socket.ConnectAsync(PortalIp, HttpPort);
            var done = await Task.WhenAny(task, Task.Delay(timeoutMs));
            return done == task && socket.Connected;
        }
        catch { return false; }
    }

    private string BaseUrl => $"http://{PortalIp}:{HttpPort}";

    public async Task<AccountStatus?> GetAccountStatus()
    {
        var doc = await ChkStatus();
        if (doc == null) return null;
        using (doc)
        {
            var r = doc.RootElement;
            long L(string k) => r.TryGetProperty(k, out var v) && long.TryParse(v.ToString(), out var n) ? n : 0;
            string S(string k) => r.TryGetProperty(k, out var v) ? v.ToString() : "";
            return new AccountStatus(
                (int)L("time"), L("flow"), L("fee"), L("fsele") == 1,
                S("uid"), S("NID"), (int)L("ispid"), S("stime"), S("etime"));
        }
    }

    public async Task<JsonDocument?> ChkStatus()
    {
        // /drcom/chkstatus lives on port 80 (portal root), not the eportal port 801
        var url = $"http://{PortalIp}/drcom/chkstatus?callback=dr1001&v={Rand()}&lang=zh&jsVersion={JsVersion}";
        return await GetJsonp(url);
    }

    public async Task<LoginResult> Login(string username, string password, string ispSuffix)
    {
        var account = $",0,{username}{ispSuffix}";
        var data = new Dictionary<string, object>
        {
            ["login_method"] = 1,
            ["user_account"] = account,
            ["user_password"] = password,
            ["wlan_user_ip"] = BindIp,
            ["wlan_user_ipv6"] = "",
            ["wlan_user_mac"] = "000000000000",
            ["wlan_ac_ip"] = "",
            ["wlan_ac_name"] = "",
            ["jsVersion"] = JsVersion,
            ["login_t"] = "0",
            ["js_status"] = "0",
            ["is_page"] = "1",
            ["is_page_new"] = int.Parse(Rand()),
            ["terminal_type"] = 1,
            ["lang"] = "zh-cn",
            ["rcn"] = "",
        };
        var paramsEnc = AesEncrypt(JsonSerializer.Serialize(data));
        var url = $"{BaseUrl}/eportal/portal/login?params={Uri.EscapeDataString(paramsEnc)}&callback=dr1001&jsVersion={JsVersion}&v={Rand()}&lang=zh";
        var body = await GetStringRaw(url) ?? "";
        var json = ExtractJson(body) ?? "";
        try
        {
            using var doc = JsonDocument.Parse(json);
            var ok = doc.RootElement.TryGetProperty("result", out var r) && (r.ToString() == "1" || r.ToString() == "ok");
            var msg = doc.RootElement.TryGetProperty("msg", out var m) ? m.ToString() : "";
            return new LoginResult(ok, msg, json);
        }
        catch { return new LoginResult(false, "unexpected response", body); }
    }

    public async Task<LogoutResult> Logout()
    {
        var data = new Dictionary<string, object>
        {
            ["login_method"] = 1,
            ["user_account"] = "drcom",
            ["user_password"] = "123",
            ["ac_logout"] = 0,
            ["register_mode"] = 1,
            ["wlan_user_ip"] = BindIp,
            ["wlan_user_ipv6"] = "",
            ["wlan_vlan_id"] = 0,
            ["wlan_user_mac"] = "000000000000",
            ["wlan_ac_ip"] = "",
            ["wlan_ac_name"] = "",
            ["jsVersion"] = JsVersion,
        };
        var paramsEnc = AesEncrypt(JsonSerializer.Serialize(data));
        var url = $"{BaseUrl}/eportal/portal/logout?params={Uri.EscapeDataString(paramsEnc)}&callback=dr1001&jsVersion={JsVersion}&v={Rand()}&lang=zh";
        var body = await GetStringRaw(url) ?? "";
        var json = ExtractJson(body) ?? "";
        try
        {
            using var doc = JsonDocument.Parse(json);
            var ok = doc.RootElement.TryGetProperty("result", out var r) && (r.ToString() == "1" || r.ToString() == "ok");
            var msg = doc.RootElement.TryGetProperty("msg", out var m) ? m.ToString() : "";
            return new LogoutResult(ok, msg, json);
        }
        catch { return new LogoutResult(false, "unexpected response", body); }
    }

    public async Task<OnlineStatus> OnlineList()
    {
        var url = $"{BaseUrl}/eportal/portal/online_list?callback=dr1001&v={Rand()}&lang=zh&jsVersion={JsVersion}&wlan_user_ip={BindIp}";
        var doc = await GetJsonp(url);
        var list = new List<OnlineSession>();
        if (doc == null) return new OnlineStatus(false, list);
        using (doc)
        {
            if (doc.RootElement.TryGetProperty("list", out var arr) && arr.ValueKind == JsonValueKind.Array)
            {
                foreach (var item in arr.EnumerateArray())
                {
                    string S(string k) => item.TryGetProperty(k, out var v) ? v.ToString() : "";
                    long L(string k) => long.TryParse(S(k), out var n) ? n : 0;
                    list.Add(new OnlineSession(
                        S("user_account"), S("online_time"), (int)L("time_long"),
                        L("uplink_bytes"), L("downlink_bytes"), S("online_mac"), S("nas_ip"),
                        S("is_perceive") == "1", S("is_radius_auth") == "1", S("is_bind_mac") == "1"));
                }
            }
        }
        return new OnlineStatus(list.Count > 0, list);
    }

    /// <summary>Resolve portal IP from chkstatus ss6/v4serip if not set.</summary>
    public async Task<string?> ResolvePortalIp(string bindIp)
    {
        BindIp = bindIp;
        try
        {
            var doc = await ChkStatus();
            if (doc != null)
            {
                using (doc)
                {
                    foreach (var k in new[] { "ss6", "v4serip" })
                    {
                        if (doc.RootElement.TryGetProperty(k, out var v))
                        {
                            var s = v.ToString().Trim();
                            if (IPAddress.TryParse(s, out var ip) && !ip.Equals(IPAddress.Any)) return s;
                        }
                    }
                }
            }
        }
        catch { }
        return null;
    }
}
