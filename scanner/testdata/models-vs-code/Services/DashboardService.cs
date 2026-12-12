public class DashboardService : IDashboardService
{
    private readonly IOrderRepository _orders;
    private readonly ILogger<DashboardService> _logger;

    public DashboardService(IOrderRepository orders, ILogger<DashboardService> logger)
    {
        _orders = orders;
        _logger = logger;
    }

    public async Task<decimal> GetTotals(string cinemaId) => await _orders.SumFor(cinemaId);
    public async Task<int> GetCount(string cinemaId) => await _orders.CountFor(cinemaId);
}
