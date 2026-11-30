import argparse

from tally.core import load_rows, totals


def main(argv=None):
    parser = argparse.ArgumentParser(prog="tally")
    sub = parser.add_subparsers(dest="command", required=True)
    report = sub.add_parser("report", help="print per-category totals")
    report.add_argument("file")
    args = parser.parse_args(argv)
    if args.command == "report":
        for category, amount in sorted(totals(load_rows(args.file)).items()):
            print(f"{category}\t{amount:.2f}")
    return 0
