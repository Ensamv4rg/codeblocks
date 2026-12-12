using Microsoft.AspNetCore.Mvc;

[ApiVersion("1")]
[Route("api/v{version:apiVersion}/[controller]")]
[ApiController]
public class AccountsController : ControllerBase
{
    private readonly IAccountService accountService;
    private readonly IMapper mapper;

    public AccountsController(IAccountService accountService, IMapper mapper)
    {
        this.accountService = accountService;
        this.mapper = mapper;
    }

    // Actions named Get...: code, not property getters.
    [HttpGet("GetAccount")]
    public async Task<IActionResult> GetAccount(string id) => Ok(mapper.Map<AccountDto>(await accountService.GetById(id)));

    [HttpGet("GetBalance")]
    public async Task<IActionResult> GetBalance(string id) => Ok(await accountService.GetBalance(id));
}
