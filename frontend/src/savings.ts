export type Decision = {
  ID: number;
  Resource: string;
  Scope: number;
  Status: string;
  Note: string;
  Actor: string;
  CreatedAt: string;
  Name: string;
  Native: string;
  Product: string;
  Rule: string;
  Current: string;
  Target: string;
  Evidence: string;
  Period: string;
  Baseline: number | null;
  Quote: number | null;
};
export type Offer = Decision & {
  Live: boolean;
  Eligible: boolean;
  Writable: boolean;
  Renewal: boolean;
  Reason: string;
  Tags: Record<string, string> | null;
  ZeroReview: string[] | null;
  Savings: Record<string, number>;
};
export type Verified = {
  Month: string;
  Value: number;
  Actor: string;
  Note: string;
  Resource: string;
  Scope: number;
  Difference: number;
  Decision: number;
};
export const money = (n?: number | null) =>
  n == null
    ? "—"
    : "¥" +
      (n / 1e6).toLocaleString("zh-CN", {
        minimumFractionDigits: 2,
        maximumFractionDigits: 2,
      });
