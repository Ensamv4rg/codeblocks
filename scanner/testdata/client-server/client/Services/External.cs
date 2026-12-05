namespace Client.Services;

public class GeoOptions
{
    public string BaseUrl { get; init; } = "https://maps.example.com";
}

public class GeoClient
{
    private readonly GeoOptions _o;
    private readonly HttpClient _http = new();

    public async Task Lookup(string q)
    {
        var url = $"{_o.BaseUrl}/v1/geocode?q={q}";
        using var req = new HttpRequestMessage(HttpMethod.Get, url);
        await _http.SendAsync(req);
    }
}

public class KeepAlive
{
    private readonly IConfiguration _config;
    private readonly HttpClient _http = new();

    public async Task Ping()
    {
        var baseUrl = _config["KEEPALIVE_URL"];
        await _http.GetAsync(baseUrl + "/health");
    }
}

public class Mystery
{
    private readonly HttpClient _http = new();

    public async Task Call() => await _http.GetAsync(Pick());
}
