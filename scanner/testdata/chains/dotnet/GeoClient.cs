public class LinkDto
{
    public string Url { get; set; } = "https://decoy.example.org/";
    public string Title { get; set; } = "";
}

public class GeoClient
{
    private readonly HttpClient _http;

    public GeoClient(HttpClient http) { _http = http; }

    public async Task<string> Lookup(LinkDto dto)
    {
        var res = await _http.GetAsync($"v1/geocode?q={dto.Title}");
        return await res.Content.ReadAsStringAsync();
    }
}
