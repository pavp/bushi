import csv


def load_rows(path):
    with open(path, newline="", encoding="utf-8") as f:
        return [
            {"date": row["date"], "category": row["category"], "amount": row["amount"]}
            for row in csv.DictReader(f)
        ]


def totals(rows):
    sums = {}
    for row in rows:
        sums[row["category"]] = sums.get(row["category"], 0.0) + float(row["amount"])
    return {category: round(amount, 2) for category, amount in sums.items()}
