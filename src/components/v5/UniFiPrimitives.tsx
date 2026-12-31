/** Thin barrel re-exporting all UniFi V5 UI primitives so existing callers remain unchanged. */
export {
  Seg,
  CapsuleSeg,
  OutlineSeg,
  TabPanel,
  type SegOption,
  type SegProps,
} from "./primitives/SegControl";

export {
  ProbeVendorLogo,
  VendorLatencyGrid,
  rateSpanLabel,
  DualAreaChart,
  InlineSparkline,
  TrafficSparkline,
  SignalBars,
  WifiSignalRuler,
} from "./primitives/Charts";

export {
  CenteredModal,
  ModalHeader,
  ConfirmDialog,
} from "./primitives/ModalPrimitives";

export {
  HomeLabBrandH,
  PortSocketSvg,
  DriveActivityLeds,
  SafeModePicker,
  UniFiSlider,
  UniFiCheckbox,
  UniFiSelect,
  MobileGlassHeader,
  InsetKeyValueRow,
} from "./primitives/FormPrimitives";

export {
  InstrumentPanel,
  KpiMetricTile,
  PrecisionGauge,
  SegmentedCapacityBar,
  MiniSparkline,
  InstrumentSkeleton,
  ActionEmptyState,
  type TelemetryTone,
  type CapacitySegment,
} from "./primitives/TelemetryKit";

export { fmtMbps, fmtCompactRate, fmtGb, fmtUptimeZh } from "../../lib/format";
