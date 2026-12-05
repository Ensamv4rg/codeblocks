using Client.Services;

namespace Client.Pages;

public class ItemPage
{
    private readonly ApiClient _api;

    public ItemPage(ApiClient api) { _api = api; }

    public async Task OnLoad(int id)
    {
        var item = await _api.GetAsync<Item>($"/items/{id}");
    }

    public async Task Submit(Order order)
    {
        await _api!.PostAsync<Order>("/orders", order);
    }
}
