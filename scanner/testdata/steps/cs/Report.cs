public class Report
{
    private readonly HttpClient _http = new();

    public async Task<string> A() => await _http.GetStringAsync("https://a.example.com/x");
    public async Task<string> B() => await _http.GetStringAsync("https://b.example.com/y");
    public async Task Upload(string a, string b) => await _http.PostAsync("https://c.example.com/z", null);

    public async Task Build()
    {
        var ta = A();
        var tb = B();
        await Task.WhenAll(ta, tb);
        await Upload(ta.Result, tb.Result);
    }
}
