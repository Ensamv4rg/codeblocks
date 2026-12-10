public partial class LoginPage : ContentPage
{
    private readonly HttpClient _http = new() { BaseAddress = new Uri("https://api.example-shop.com") };

    [RelayCommand]
    private async Task SignIn() => await _http.PostAsync("/auth/login", null);

    private async void OnRefreshClicked(object sender, EventArgs e) => await _http.GetAsync("/me");

    protected override async void OnAppearing() => await _http.GetAsync("/feed");

    // Only changes what's on screen: not traffic.
    private void OnToggleClicked(object sender, EventArgs e) => Toggle();

    private void Toggle() { }
}
