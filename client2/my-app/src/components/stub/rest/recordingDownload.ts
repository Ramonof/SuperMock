export function downloadRecordingFile(name: string, data: Blob) {
    const link = document.createElement("a");
    const href = URL.createObjectURL(data);
    link.href = href;
    link.download = name;
    try {
        link.click();
    } finally {
        setTimeout(() => URL.revokeObjectURL(href), 0);
    }
}

export function downloadSnapshot(name: string, data: {mappings: unknown[]}) {
    if (data.mappings.length) {
        downloadRecordingFile(name, new Blob([JSON.stringify(data)], {type: "application/json"}));
    }
    return data.mappings.length;
}
