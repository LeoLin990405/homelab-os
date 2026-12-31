package policy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/sysx"
)

func (c *ControlPlane) save(st Persist) error {
	st.Boot = c.boot
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if c.writeFile != nil {
		return c.writeFile(c.path, b)
	}
	return sysx.Replace(c.path, b, 0o600, true)
}

func (c *ControlPlane) confirmingPath() string { return c.path + ".confirming" }

func (c *ControlPlane) writeConfirming() error {
	marker := c.confirmingPath()
	if c.writeFile != nil {
		return c.writeFile(marker, []byte("1"))
	}
	return sysx.Replace(marker, []byte("1"), 0o600, true)
}

// clearConfirming removes the marker only after its absence is durable enough
// that a crash cannot resurrect it beside an untrusted ctl.json.
func (c *ControlPlane) clearConfirming() error {
	return c.retireConfirming(true)
}

func (c *ControlPlane) retireConfirming(restoreOnSyncFail bool) error {
	marker := c.confirmingPath()
	err := os.Remove(marker)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var syncErr error
	switch {
	case c.syncConfirming != nil:
		syncErr = c.syncConfirming()
	case c.writeFile != nil:
		// Tests replace disk writes and do not need a directory Sync.
	default:
		d, err := os.Open(filepath.Dir(marker))
		if err != nil {
			syncErr = err
		} else {
			syncErr = d.Sync()
			d.Close()
		}
	}
	if syncErr == nil {
		return nil
	}
	if restoreOnSyncFail {
		if err := c.writeConfirming(); err != nil {
			return errors.Join(syncErr, err)
		}
	}
	return syncErr
}

// saveConfirmed publishes a completed restriction. A durable confirming marker
// stays until the new file is saved and only then is retired, so a
// rename-then-Sync failure cannot be restored as success after reboot.
func (c *ControlPlane) saveConfirmed(st Persist) error {
	if err := c.writeConfirming(); err != nil {
		return err
	}
	if err := c.save(st); err != nil {
		return err
	}
	return c.clearConfirming()
}

// nft runs one bounded kernel command without holding the state mutex.
func (c *ControlPlane) nft(ctx context.Context, limit time.Duration, stdin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return c.Runner.NFT(ctx, stdin, args...)
}

// TableListed reports whether `nft list tables` output contains the control table.
func TableListed(out []byte) bool {
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == "table inet "+CtlTable {
			return true
		}
	}
	return false
}

// openKernel removes the table and reports whether the kernel is confirmed to
// carry no control rules. Even a successful delete must be read back.
func (c *ControlPlane) openKernel(ctx context.Context) bool {
	ctx = context.WithoutCancel(ctx)
	// Deleting an already absent table also returns an error. In both cases
	// the subsequent listing, not the delete exit code, determines the outcome.
	_, _ = c.nft(ctx, DeleteTimeout, "", "delete", "table", "inet", CtlTable)
	return c.verifyClear(ctx, false)
}

// Read back only our table. A failed or incomplete listing cannot prove
// that forwarding is open or that a new limit was installed.
func (c *ControlPlane) verifyClear(ctx context.Context, guarded bool) bool {
	if !guarded {
		out, err := c.nft(ctx, ListTimeout, "", "list", "tables")
		return err == nil && !TableListed(out)
	}
	out, err := c.nft(ctx, ListTimeout, "", "list", "table", "inet", CtlTable)
	table := strings.Join(strings.Fields(string(out)), " ")
	return err == nil && strings.HasPrefix(table, "table inet "+CtlTable+" {") &&
		strings.Contains(table, "ether saddr @guard") && !strings.Contains(table, "hook forward") &&
		!strings.Contains(table, "hook prerouting") && !strings.Contains(table, "chain restricted")
}

func (c *ControlPlane) verifyLimit(ctx context.Context, e Entry) bool {
	name := "paused"
	if e.Mode == ModeLAN {
		name = "lanonly"
	}
	out, err := c.nft(ctx, ListTimeout, "", "list", "set", "inet", CtlTable, name)
	if err != nil {
		return false
	}
	body := strings.ToLower(string(out))
	_, elems, ok := strings.Cut(body, "elements = {")
	if !ok {
		return false
	}
	elems, _, ok = strings.Cut(elems, "}")
	if !ok {
		return false
	}
	for _, member := range strings.Split(elems, ",") {
		fields := strings.Fields(member)
		if len(fields) > 0 && UpperMAC(fields[0]) == e.MAC {
			return e.Deadline == 0 || strings.Contains(member, "timeout ")
		}
	}
	return false
}

func (c *ControlPlane) publishLocked() {
	v := &View{Limits: len(c.St.Entries), Unknown: c.kernel == KernelUnknown, Note: c.unsaved}
	if c.kernel == KernelOpen {
		v.Limits = 0
		v.Note = UnsavedLift
	}
	c.view.Store(v)
}

// settle makes a confirmed outcome visible.
func (c *ControlPlane) settle(st Persist, kernel KernelState) {
	c.Mu.Lock()
	c.St, c.kernel = st, kernel
	c.scheduleLocked()
	c.publishLocked()
	c.Mu.Unlock()
}

func (c *ControlPlane) setKernel(kernel KernelState) {
	c.Mu.Lock()
	c.kernel = kernel
	c.publishLocked()
	c.Mu.Unlock()
}

// noteSaved records whether the state file matches memory. On a successful
// save it also retires .confirming without restoring it on Sync failure, and
// returns that retire error so Clear cannot report saved=true with a sticky
// marker that would discard Guard on the next boot. Marker retire runs before
// clearing unsaved so a slow Sync failure cannot briefly publish a clean view.
func (c *ControlPlane) noteSaved(epoch uint64, err error) error {
	c.Mu.Lock()
	if epoch != c.clears.Load() {
		c.Mu.Unlock()
		return err
	}
	if err != nil {
		c.unsaved = UnsavedLift
		c.publishLocked()
		c.Mu.Unlock()
		return err
	}
	c.Mu.Unlock()
	if clearErr := c.retireConfirming(false); clearErr != nil {
		c.Mu.Lock()
		if epoch == c.clears.Load() {
			c.unsaved = UnsavedLift
			c.publishLocked()
		}
		c.Mu.Unlock()
		return clearErr
	}
	c.Mu.Lock()
	if epoch == c.clears.Load() {
		c.unsaved, c.loadErr = "", ""
		c.publishLocked()
	}
	c.Mu.Unlock()
	return nil
}

func (c *ControlPlane) errorLocked() string {
	switch {
	case c.kernel == KernelUnknown:
		return ErrKernel.Error()
	case c.kernel == KernelOpen && len(c.St.Entries)+len(c.St.Guard) > 0:
		return "内核规则未加载，设备未受限"
	case c.loadErr != "":
		return c.loadErr
	}
	return c.unsaved
}

// If rescue took over during a save, replace the obsolete journal as soon
// as the filesystem recovers. The rescue caller never waits for this writer.
func (c *ControlPlane) finishWrite(epoch uint64) {
	c.Mu.Lock()
	for latest := c.clears.Load(); latest != epoch; latest = c.clears.Load() {
		epoch = latest
		lifted := c.St.clone()
		c.Mu.Unlock()
		if err := c.noteSaved(latest, c.save(lifted)); err != nil {
			log.Printf("control plane deferred journal save failed: %v", err)
			c.Mu.Lock()
			break
		}
		c.Mu.Lock()
	}
	c.gate.Release()
	c.Mu.Unlock()
}

// Enter the next kernel step only if no rescue superseded this transaction.
func (c *ControlPlane) beginApply(ctx context.Context, epoch uint64) error {
	if err := c.apply.Acquire(ctx); err != nil {
		return err
	}
	if epoch != c.clears.Load() {
		c.apply.Release()
		return ErrBusy
	}
	return nil
}

// rollback is entered with the kernel slot held. Release it before saving.
func (c *ControlPlane) rollback(ctx context.Context, epoch uint64, prev Persist, detail string) error {
	err := c.failed(ctx, prev, detail)
	c.apply.Release()
	// Keep .confirming until prev is durable. After save(prev) succeeds, prev is
	// authoritative: retire the marker without restoreOnSyncFail.
	saveErr := c.save(prev)
	if noteErr := c.noteSaved(epoch, saveErr); noteErr != nil {
		saveErr = noteErr
	}
	if err != nil {
		return err
	}
	return saveErr
}

// failed handles a load the kernel did not confirm. The table is removed, the
// previous state is put back if possible, and nothing is called open unless
// the removal was confirmed.
func (c *ControlPlane) failed(ctx context.Context, prev Persist, detail string) error {
	ctx = context.WithoutCancel(ctx)
	prev, _ = Prune(prev, int64(c.uptime()))
	state := KernelUnknown
	if c.openKernel(ctx) {
		state = KernelSynced
		if len(prev.Entries)+len(prev.Guard) > 0 {
			now := int64(c.uptime())
			if _, err := c.nft(ctx, LoadTimeout, BuildCtlScript(c.Topology(), Rules(prev, now)), "-f", "-"); err != nil {
				state = KernelOpen
				if !c.openKernel(ctx) {
					state = KernelUnknown
				}
			}
		}
	}
	c.settle(prev, state)
	switch state {
	case KernelSynced:
		return errors.New("规则加载失败，原有状态未变: " + detail)
	case KernelOpen:
		c.recordAudit("operation", "critical", "设备限制规则加载失败，已放行全部设备", nil)
		return errors.New("规则加载失败，已放行全部设备: " + detail)
	}
	c.recordAudit("operation", "critical", "设备限制规则加载失败，内核状态未知", nil)
	return ErrKernel
}

// Tickets make the second step a server decision: short lived, single use and
// bound to the exact action, parameters and requesting address.
func ticketKey(action, params, ip string) [32]byte {
	return sha256.Sum256([]byte(action + "\x00" + params + "\x00" + ip))
}

func (c *ControlPlane) ticketNow() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Issue creates a short-lived single-use confirmation ticket.
func (c *ControlPlane) Issue(action, params, ip string) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw[:])
	now := c.ticketNow()
	c.Mu.Lock()
	defer c.Mu.Unlock()
	var oldest string
	for k, t := range c.tickets {
		if now.After(t.exp) {
			delete(c.tickets, k)
		} else if oldest == "" || t.exp.Before(c.tickets[oldest].exp) {
			oldest = k
		}
	}
	if len(c.tickets) >= MaxTicket {
		delete(c.tickets, oldest)
	}
	c.tickets[token] = ticketRecord{key: ticketKey(action, params, ip), exp: now.Add(TicketTTL)}
	return token, nil
}

// Redeem verifies and spends a confirmation ticket.
func (c *ControlPlane) Redeem(token, action, params, ip string) error {
	c.Mu.Lock()
	t, ok := c.tickets[token]
	delete(c.tickets, token) // a wrong guess also spends it
	c.Mu.Unlock()
	if !ok || c.ticketNow().After(t.exp) || t.key != ticketKey(action, params, ip) {
		return ErrTicket
	}
	return nil
}

// Op resolves who is asking. A LAN operator whose hardware
// address is unknown cannot be protected from locking itself out, so the write
// is refused.
func (c *ControlPlane) Op(r *http.Request, probe bool) (Operator, error) {
	op := Operator{IP: httpx.ClientIP(r)}
	ip := net.ParseIP(op.IP)
	if ip == nil {
		op.Unverified = true
		return op, ErrOperator
	}
	if v4 := ip.To4(); ip.IsLoopback() || (v4 != nil && v4[0] == 100 && v4[1]&0xc0 == 64) {
		return op, nil
	}
	c.withClientMaps(func(_, _, ipToMac, _ map[string]string) {
		op.MAC = UpperMAC(ipToMac[op.IP])
	})
	if op.MAC == "" && probe && c.Runner != nil && c.Runner.Neigh != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		op.MAC = c.Runner.Neigh(ctx, op.IP)
	}
	if op.MAC == "" {
		op.Unverified = true
		return op, ErrOperator
	}
	return op, nil
}

// RescueView reads the lock-free snapshot shown on the rescue page.
func RescueView() View {
	if c := rescueCtl.Load(); c != nil {
		if v := c.view.Load(); v != nil {
			out := *v
			if c.deps.Policy6 != nil {
				p6 := c.deps.Policy6()
				out.Limits += p6.ActiveCount
				out.Unknown = out.Unknown || p6.KernelUnknown
				if p6.ReleasePending {
					out.Note = UnsavedLift
				}
			}
			return out
		}
	}
	return View{}
}

// RescueClear handles POST /clear on the rescue listener.
func RescueClear(w http.ResponseWriter, r *http.Request, rescueHost string) {
	if r.Header.Get("Origin") != "https://"+rescueHost {
		httpx.WriteAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "origin")
		return
	}
	c := rescueCtl.Load()
	if c == nil {
		httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, rescueText(prefersEnglish(r), "管控未运行"))
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancel()
	saved, err := c.Clear(ctx)
	level, status := "warn", "ok"
	switch {
	case err != nil:
		level, status = "critical", "failed"
		log.Printf("rescueClear failed: %v", err)
	case !saved:
		status = "unsaved"
	}
	c.recordAudit("operation", level, "救援入口清空全部设备限制", map[string]string{"client": httpx.ClientIP(r), "status": status})
	releasePending := c.deps.Policy6 != nil && c.deps.Policy6().ReleasePending
	switch {
	case errors.Is(err, ErrBusy):
		httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeBusy, rescueText(prefersEnglish(r), "正在处理另一项变更，请重试"))
	case errors.Is(err, ErrGuardLost) && !saved:
		httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, rescueText(prefersEnglish(r), "限制已全部解除，管理入口保护未能保留；"+UnsavedLift))
	case errors.Is(err, ErrGuardLost):
		httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, rescueText(prefersEnglish(r), "限制已全部解除，管理入口保护未能保留"))
	case releasePending:
		httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, rescueText(prefersEnglish(r), UnsavedLift))
	case err != nil:
		httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, rescueText(prefersEnglish(r), "未能确认限制已解除，请返回重试"))
	default:
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}
