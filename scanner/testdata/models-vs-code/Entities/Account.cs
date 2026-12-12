// An entity with a little behaviour is still data.
public class Account
{
    public string Id { get; set; }
    public decimal Balance { get; set; }
    public string Owner { get; set; }

    public bool IsEmpty() => Balance == 0;
}

public class AccountDto
{
    public string Id { get; set; }
    public decimal Balance { get; set; }
}

// A page of results: IEnumerable<T> is data, not a collaborator.
public class PagedResult<T>
{
    public IEnumerable<T> Items { get; set; }
    public int Total { get; set; }
}
