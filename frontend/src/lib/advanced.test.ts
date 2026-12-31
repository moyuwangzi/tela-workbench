import { describe, expect, it } from "vitest";
import { changed, compact, nearest, tuningBody } from "./advanced";

describe("advanced settings", () => {
  it("keeps only what is set", () => {
    expect(compact({ seed: "", steps: "", cfg: "", negative: "", guidance: false, dials: [], spark: "" })).toBeUndefined();
    expect(compact({ steps: 8, spark: "off", effort: "none", seed: 0 })).toEqual({ steps: 8, spark: "off", effort: "none", seed: 0 });
    expect(changed({ steps: 8, slg: true })).toBe(2);
  });
  it("sends numbers or null", () => {
    expect(tuningBody({ shift: "6", spark: "on", spark_keep: 0.3 })).toMatchObject({ shift: 6, spark: "on", spark_keep: 0.3 });
    expect(tuningBody({ shift: "", spark: "off", spark_keep: 0.3 })).toMatchObject({ shift: null, spark_keep: null, sampler: "" });
  });
  it("maps a level to the nearest one", () => {
    expect(nearest(["none", "low", "high", "max"], "medium")).toBe("low");
    expect(nearest(["none", "high"], "minimal")).toBe("high");
    expect(nearest(["low", "high"], "none")).toBe("low");
    expect(nearest([], "high")).toBe("");
  });
});
