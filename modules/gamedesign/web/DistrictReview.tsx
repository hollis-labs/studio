import { CheckCircle2, Download, FileJson, LockKeyhole } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogHeader,
	DialogTitle,
	DialogDescription,
	DialogBody,
	DialogFooter,
} from "@/components/ui/dialog";
import { DropZone } from "@/components/ui/drop-zone";
import { SectionLabel } from "@/components/ui/section-label";
import { DistrictMap } from "./DistrictMap";
import { type District, parseDistrict, variantNames } from "./districtModel";

type Props = {
	district: District;
	mode: "review" | "open";
	onOpen: (copy: District) => void;
	onClose: () => void;
};

export function DistrictReview({ district, mode, onOpen, onClose }: Props) {
	const [reading, setReading] = useState(false);
	const [error, setError] = useState("");
	const [checked, setChecked] = useState<District>();
	const importing = mode === "open";
	const current = importing ? checked : district;
	const read = async (files: File[]) => {
		setError("");
		setChecked(undefined);
		setReading(true);
		try {
			if (files.length !== 1 || files[0].size > 128 * 1024)
				throw new Error("Choose one district JSON file up to 128 KiB.");
			const raw = JSON.parse(await files[0].text());
			setChecked(parseDistrict(raw));
		} catch (e) {
			setError(
				e instanceof SyntaxError
					? "Invalid JSON. Select a district exported by Studio."
					: e instanceof Error
						? e.message
						: "Unable to open this district.",
			);
		} finally {
			setReading(false);
		}
	};
	function download() {
		try {
			const copy = parseDistrict(district);
			const url = URL.createObjectURL(
				new Blob([JSON.stringify(copy, null, 2) + "\n"], {
					type: "application/json",
				}),
			);
			const a = document.createElement("a");
			a.href = url;
			a.download = `waterfront-${copy.seed}-${copy.variant + 1}-r${copy.revision}.json`;
			a.click();
			window.setTimeout(() => URL.revokeObjectURL(url), 30000);
			onClose();
		} catch (e) {
			setError(
				e instanceof Error ? e.message : "Unable to export this district.",
			);
		}
	}
	return (
		<Dialog
			open
			onOpenChange={(v) => {
				if (!v) onClose();
			}}
		>
			<DialogContent width="md">
				<DialogHeader>
					<DialogTitle>
						{importing ? "Reopen a district" : "Export district"}
					</DialogTitle>
					<DialogDescription>
						{importing
							? "Check a file before opening it on the canvas."
							: "Destination · JSON download to this device"}
					</DialogDescription>
				</DialogHeader>
				<DialogBody>
					<div className="space-y-4">
						{importing && (
							<DropZone
								state={reading ? "busy" : "idle"}
								label="Choose a district"
								description="Drop a district JSON file here. Room packs open in the diner."
								onFiles={(files) => void read(files)}
							/>
						)}
						{error && (
							<p
								role="alert"
								className="break-words type-body text-destructive"
							>
								{error}
							</p>
						)}
						{current && (
							<>
								<div className="flex items-center gap-3 rounded-lg border border-border bg-well p-3">
									<div className="h-16 w-24 shrink-0">
										<DistrictMap district={current} small />
									</div>
									<div className="min-w-0">
										<div className="type-title font-semibold">
											{variantNames[current.variant]}
										</div>
										<p className="type-label text-muted-foreground">
											Seed {current.seed} · Revision {current.revision} · 900 ×
											560 m
										</p>
									</div>
								</div>
								<div className="space-y-2">
									<SectionLabel>District geometry · v1</SectionLabel>
									<p className="flex items-center gap-2 type-chrome">
										<CheckCircle2 className="size-4 shrink-0 text-success" />
										Shoreline, {current.streets.length} streets and{" "}
										{current.blocks.length} footprints
									</p>
									<p className="flex items-center gap-2 type-chrome">
										<LockKeyhole className="size-4 shrink-0 text-link" />
										{current.locks.length} protected · {current.manual.length}{" "}
										hand-edited
									</p>
									<p className="flex items-center gap-2 type-chrome">
										<FileJson className="size-4 shrink-0 text-muted-foreground" />
										Seed, layout and change history
									</p>
								</div>
								<div className="space-y-1 border-t border-border pt-3">
									<SectionLabel>Author copy</SectionLabel>
									<p className="type-chrome text-muted-foreground">
										Includes the briefing location. Interiors and private notes
										stay separate. No project or game records change.
									</p>
								</div>
							</>
						)}
					</div>
				</DialogBody>
				<DialogFooter>
					<Button variant="outline" onClick={onClose}>
						Cancel
					</Button>
					{importing ? (
						<Button
							disabled={!checked || reading}
							onClick={() => {
								if (checked) {
									onOpen(checked);
									onClose();
								}
							}}
						>
							Open copy
						</Button>
					) : (
						<Button onClick={download}>
							<Download />
							Export district JSON
						</Button>
					)}
				</DialogFooter>
			</DialogContent>
		</Dialog>
	);
}
