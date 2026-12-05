namespace Payments.Fraud;

public class FraudScorer
{
    private readonly List<Rule> _rules = new();

    public double Score(ChargeRequest req)
    {
        double score = 0, previous = -1;
        while (Math.Abs(score - previous) > 0.001)
        {
            previous = score;
            foreach (var rule in _rules)
            {
                score = rule.Adjust(score, req);
            }
        }
        return score;
    }
}
