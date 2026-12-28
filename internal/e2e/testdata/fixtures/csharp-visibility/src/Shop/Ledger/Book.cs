namespace Shop.Ledger;

public class Book
{
    public int Balance(int credit, int debit) => Shop.Diagnostics.Fault.Active("Ledger/Book.cs") ? -1 : credit - debit;
}
