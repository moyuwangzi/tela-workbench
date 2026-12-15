// 体检 bookkeeping shared by the shell and the page: how many checks fail (a dot on 设置 in the rail), and
// whether to open the page by itself — once for each new set of failing checks, not on every start.
import { ref } from "vue";

interface Summary { checks: { id: string; status: string }[]; counts: Record<string, number> }

const KEY = "tela.checkup.seen";
export const checkupFails = ref(0);

const failing = (r: Summary) => r.checks.filter((c) => c.status === "fail").map((c) => c.id).sort().join(",");

/** The page was looked at: remember what failed then. */
export function checkupSeen(r: Summary): void {
  checkupFails.value = r.counts.fail || 0;
  localStorage.setItem(KEY, failing(r));
}

/** At start-up: open the page if something fails that was not failing when it was last looked at. */
export function checkupShouldOpen(r: Summary): boolean {
  checkupFails.value = r.counts.fail || 0;
  const f = failing(r);
  return f !== "" && localStorage.getItem(KEY) !== f;
}
