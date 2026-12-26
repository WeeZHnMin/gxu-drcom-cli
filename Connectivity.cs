using System.Net;
using System.Net.Sockets;

namespace DrcomCli;

public static class Connectivity
{
    /// <summary>Check external internet through the WLAN interface (bound to its IP).</summary>
    public static async Task<bool> IsInternetAvailableAsync(string bindIp, int timeoutSec = 5)
    {
        if (string.IsNullOrEmpty(bindIp)) return false;
        foreach (var url in new[] { "http://www.baidu.com/", "http://connect.rom.miui.com/generate_204" })
        {
            try
            {
                var handler = new SocketsHttpHandler { UseProxy = false, AllowAutoRedirect = false };
                handler.ConnectCallback = async (ctx, ct) =>
                {
                    var socket = new Socket(AddressFamily.InterNetwork, SocketType.Stream, ProtocolType.Tcp);
                    socket.Bind(new IPEndPoint(IPAddress.Parse(bindIp), 0));
                    try { await socket.ConnectAsync(ctx.DnsEndPoint, ct); return new NetworkStream(socket, ownsSocket: true); }
                    catch { socket.Dispose(); throw; }
                };
                using var http = new HttpClient(handler) { Timeout = TimeSpan.FromSeconds(timeoutSec) };
                using var resp = await http.GetAsync(url);
                var code = (int)resp.StatusCode;
                if (code == 204) return true;
                if (code == 200)
                {
                    var body = await resp.Content.ReadAsStringAsync();
                    if (url.Contains("baidu") && body.Contains("baidu", StringComparison.OrdinalIgnoreCase)) return true;
                }
            }
            catch { }
        }
        return false;
    }
}
