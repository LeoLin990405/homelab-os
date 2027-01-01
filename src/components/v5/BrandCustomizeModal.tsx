import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  resetBrandProfile,
  updateBrandProfile,
  useBrandProfile,
  type BrandEmblemId,
  type WorkspaceDensity,
} from "../../lib/brandProfile";
import { CenteredModal, ModalHeader } from "./primitives/ModalPrimitives";
import { HomeLabBrandH } from "./primitives/FormPrimitives";

const EMBLEM_CHOICES: Array<{ id: BrandEmblemId; label: string; desc: string }> = [
  { id: "core", label: tr("矩阵中枢 L-Core"), desc: tr("L 构架 + 超级中台 2×2 核心矩阵") },
  { id: "rack", label: tr("精密机架 Rack"), desc: tr("三层刀片服务器架构徽标") },
  { id: "monogram", label: tr("极简单标 L-Mono"), desc: tr("实心块面几何 L 印记") },
];

export function BrandCustomizeModal({ onClose }: { onClose: () => void }) {
  const profile = useBrandProfile();
  const [name, setName] = useState(profile.name);
  const [edition, setEdition] = useState(profile.edition);
  const [tagline, setTagline] = useState(profile.tagline);
  const [emblem, setEmblem] = useState<BrandEmblemId>(profile.emblem);
  const [density, setDensity] = useState<WorkspaceDensity>(profile.density);

  const handleSave = () => {
    updateBrandProfile({ name, edition, tagline, emblem, density });
    onClose();
  };

  const handleReset = () => {
    const def = resetBrandProfile();
    setName(def.name);
    setEdition(def.edition);
    setTagline(def.tagline);
    setEmblem(def.emblem);
    setDensity(def.density);
  };

  return (
    <CenteredModal open onClose={onClose} maxWidth={440}>
      <div className="flex flex-col gap-4 p-5">
        <ModalHeader
          title={tr("中台个性化配置")}
          subtitle={tr("定制你的专属徽标、控制台名称与显示密度（仅保存在本机）")}
          onClose={onClose}
        />

        <div className="flex items-center justify-between gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3.5 py-3">
          <div className="flex items-center gap-2.5">
            <HomeLabBrandH size={26} emblem={emblem} />
            <div className="flex flex-col">
              <div className="flex items-center gap-1.5">
                <span className="text-[14px] font-semibold tracking-[-0.02em] text-[var(--u5-ink)]">
                  {name.trim() || "HomeLab"}
                </span>
                {edition.trim() && (
                  <span className="u5-mono rounded-[3px] bg-[var(--u5-ink)] px-1.5 py-[1px] text-[11px] font-semibold tracking-[0.04em] text-[var(--u5-canvas)] uppercase">
                    {edition.trim()}
                  </span>
                )}
              </div>
              {tagline.trim() && (
                <span className="text-[11px] text-[var(--u5-ink-3)]">{tagline.trim()}</span>
              )}
            </div>
          </div>
          <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">{tr("实时预览")}</span>
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">{tr("专属徽标")}</span>
          <div className="grid grid-cols-3 gap-2">
            {EMBLEM_CHOICES.map((opt) => {
              const active = emblem === opt.id;
              return (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setEmblem(opt.id)}
                  className={`flex flex-col items-center gap-1.5 rounded-[var(--u5-r-sm)] border px-2 py-2.5 text-center transition-colors ${
                    active
                      ? "border-[var(--u5-ink)] bg-[var(--u5-subtle)] text-[var(--u5-ink)]"
                      : "border-[var(--u5-hairline)] text-[var(--u5-ink-3)] hover:border-[var(--u5-border-strong)] hover:text-[var(--u5-ink)]"
                  }`}
                  title={opt.desc}
                >
                  <HomeLabBrandH size={22} emblem={opt.id} />
                  <span className="text-[11px] font-medium">{opt.label}</span>
                </button>
              );
            })}
          </div>
        </div>

        <div className="grid grid-cols-3 gap-2.5">
          <label className="col-span-2 flex flex-col gap-1">
            <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">{tr("中台名称")}</span>
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={24}
              placeholder="HomeLab"
              className="u5-input h-8 px-2.5 text-[length:var(--u5-fs-sm)]"
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">{tr("版本标")}</span>
            <input
              type="text"
              value={edition}
              onChange={(e) => setEdition(e.target.value)}
              maxLength={12}
              placeholder="Pro"
              className="u5-input u5-mono h-8 px-2.5 text-[length:var(--u5-fs-sm)]"
            />
          </label>
        </div>

        <label className="flex flex-col gap-1">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">{tr("个人签名 / 副标题")}</span>
          <input
            type="text"
            value={tagline}
            onChange={(e) => setTagline(e.target.value)}
            maxLength={48}
            placeholder={tr("Leo · 超级中台")}
            className="u5-input h-8 px-2.5 text-[length:var(--u5-fs-sm)]"
          />
        </label>

        <div className="flex items-center justify-between gap-3 border-t border-[var(--u5-hairline)] pt-3">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">{tr("信息密度")}</span>
          <div className="flex items-center gap-1">
            {(
              [
                ["standard", tr("标准")],
                ["compact", tr("高密紧凑")],
              ] as const
            ).map(([id, label]) => (
              <button
                key={id}
                type="button"
                onClick={() => setDensity(id)}
                className={`rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                  density === id
                    ? "bg-[var(--u5-selected)] text-[var(--u5-ink)]"
                    : "text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {label}
              </button>
            ))}
          </div>
        </div>

        <div className="flex items-center justify-between gap-2 border-t border-[var(--u5-hairline)] pt-3">
          <button
            type="button"
            onClick={handleReset}
            className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
          >
            {tr("恢复默认")}
          </button>
          <div className="flex items-center gap-2">
            <button type="button" onClick={onClose} className="u5-btn u5-btn-secondary h-7 px-3 text-[length:var(--u5-fs-xs)]">
              {tr("取消")}
            </button>
            <button type="button" onClick={handleSave} className="u5-btn u5-btn-primary h-7 px-3.5 text-[length:var(--u5-fs-xs)]">
              {tr("保存配置")}
            </button>
          </div>
        </div>
      </div>
    </CenteredModal>
  );
}
