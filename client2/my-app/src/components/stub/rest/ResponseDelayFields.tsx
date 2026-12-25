import { Help } from './WorkspaceHelp'
export type DelayDistribution =
    | {type: "none"}
    | {type: "fixed"; milliseconds: number}
    | {type: "uniform"; lower: number; upper: number}
    | {type: "lognormal"; median: number; sigma: number; maxValue?: number};

type Props = {
    allowFault?: boolean;
    fault: string;
    setFault: (fault: string) => void;
    chunks?: ChunkedDelay;
    setChunks: (value?: ChunkedDelay) => void;
    fixed: number;
    setFixed: (value: number) => void;
    distribution?: DelayDistribution;
    setDistribution: (value?: DelayDistribution) => void;
};

export type ChunkedDelay = {numberOfChunks: number; totalDuration: number};

function NumberField({label, value, min, max, step = 1, onChange}: {
    label: string; value: number; min: number; max?: number; step?: number | "any"; onChange: (n: number) => void;
}) {
    return <label>{label} <input type="number" required min={min} max={max} step={step}
        value={Number.isFinite(value) ? value : ""} onChange={e => onChange(e.target.valueAsNumber)} /></label>;
}

export function newDistribution(mode: string): DelayDistribution {
    switch (mode) {
        case "fixed": return {type: "fixed", milliseconds: 100};
        case "uniform": return {type: "uniform", lower: 0, upper: 100};
        case "lognormal": return {type: "lognormal", median: 80, sigma: 0.4};
        default: return {type: "none"};
    }
}

export function DistributionParameters({d, setDistribution}: {
    d: DelayDistribution; setDistribution: (d: DelayDistribution) => void;
}) {
    return <>
        {d.type === "fixed" && <NumberField label="Fixed distribution delay (ms)" value={d.milliseconds}
            min={0} max={60000} onChange={milliseconds => setDistribution({...d, milliseconds})} />}
        {d.type === "uniform" && <>
            <NumberField label="Minimum delay (ms)" value={d.lower} min={0} max={60000} onChange={lower => setDistribution({...d, lower})} />
            <NumberField label="Maximum delay (ms)" value={d.upper} min={d.lower} max={60000} onChange={upper => setDistribution({...d, upper})} />
        </>}
        {d.type === "lognormal" && <>
            <NumberField label="Median delay (ms)" value={d.median} min={Number.MIN_VALUE} max={60000} step="any" onChange={median => setDistribution({...d, median})} />
            <NumberField label="Sigma" value={d.sigma} min={Number.MIN_VALUE} step="any" onChange={sigma => setDistribution({...d, sigma})} />
            <label>Maximum delay (ms, optional) <input type="number" min={Math.ceil(d.median)} max={60000}
                placeholder="60000" value={d.maxValue ?? ""} onChange={e => setDistribution({...d, maxValue:e.target.value ? e.target.valueAsNumber : undefined})} /></label>
        </>}
    </>;
}

export default function ResponseDelayFields({allowFault = true, fault, setFault, fixed, setFixed, distribution: d, setDistribution, chunks, setChunks}: Props) {
    return <fieldset>
        <legend>Delay and faults <Help topic="delay" /></legend>
        {allowFault && <NetworkFault fault={fault} setFault={setFault} />}
        <label>Response delay mode <select aria-label="Response delay mode" value={d?.type === "fixed" ? "override-fixed" : d?.type ?? "fixed"} onChange={e => {
            const mode = e.target.value;
            setDistribution(mode === "fixed" ? undefined : newDistribution(mode === "override-fixed" ? "fixed" : mode));
        }}>
            <option value="fixed">Project delay + fixed delay</option>
            <option value="none">No initial delay</option>
            <option value="override-fixed">Override with fixed delay</option>
            <option value="uniform">Uniform</option><option value="lognormal">Log-normal</option>
        </select></label>
        {!d && <NumberField label="Response delay (ms)" value={fixed} min={0} max={60000} onChange={setFixed} />}
        {d && <DistributionParameters d={d} setDistribution={setDistribution} />}
        <label><input type="checkbox" checked={!!chunks} onChange={e => setChunks(e.target.checked ? {numberOfChunks: 5, totalDuration: 1000} : undefined)} /> Deliver body in chunks</label>
        {chunks && <>
            <NumberField label="Number of chunks" value={chunks.numberOfChunks} min={1} max={10000} onChange={numberOfChunks => setChunks({...chunks, numberOfChunks})} />
            <NumberField label="Delivery duration (ms)" value={chunks.totalDuration} min={1} max={60000} onChange={totalDuration => setChunks({...chunks, totalDuration})} />
        </>}
    </fieldset>;
}

export function NetworkFault({fault,setFault}: Pick<Props, "fault" | "setFault">) {
    return <label>Network fault <select value={fault} onChange={e => setFault(e.target.value)}>
            <option value="">Normal response</option>
            <option value="EMPTY_RESPONSE">Close before response</option>
            <option value="RANDOM_DATA_THEN_CLOSE">Send random data and close</option>
            <option value="MALFORMED_RESPONSE_CHUNK">Send a malformed response chunk</option>
            <option value="CONNECTION_RESET_BY_PEER">Reset connection</option>
        </select></label>;
}
