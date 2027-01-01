import Foundation
import Vision
import AppKit

struct TagEntry: Codable {
    let label: String
    let confidence: Double
}

struct VisionResult: Codable {
    let ok: Bool
    let engine: String
    let imagePath: String
    let wallMs: Double
    let text: String
    let lines: [String]
    let tags: [TagEntry]
    let error: String?
}

func emit(_ res: VisionResult) -> Never {
    let enc = JSONEncoder()
    enc.outputFormatting = [.withoutEscapingSlashes]
    if let data = try? enc.encode(res), let s = String(data: data, encoding: .utf8) {
        print(s)
    }
    exit(res.ok ? 0 : 1)
}

guard CommandLine.arguments.count >= 2 else {
    emit(VisionResult(ok: false, engine: "apple-vision-ane", imagePath: "", wallMs: 0, text: "", lines: [], tags: [], error: "usage: ane-vision-tagger <image_path>"))
}

let path = CommandLine.arguments[1]
let t0 = DispatchTime.now().uptimeNanoseconds

guard let img = NSImage(contentsOfFile: path),
      let cgImg = img.cgImage(forProposedRect: nil, context: nil, hints: nil) else {
    emit(VisionResult(ok: false, engine: "apple-vision-ane", imagePath: path, wallMs: 0, text: "", lines: [], tags: [], error: "failed to decode image"))
}

let textReq = VNRecognizeTextRequest()
textReq.recognitionLevel = .accurate
textReq.recognitionLanguages = ["zh-Hans", "en-US"]
textReq.usesLanguageCorrection = true

let classReq = VNClassifyImageRequest()

let handler = VNImageRequestHandler(cgImage: cgImg, options: [:])
do {
    try handler.perform([textReq, classReq])
} catch {
    let ms = Double(DispatchTime.now().uptimeNanoseconds - t0) / 1_000_000.0
    emit(VisionResult(ok: false, engine: "apple-vision-ane", imagePath: path, wallMs: (ms * 10).rounded() / 10, text: "", lines: [], tags: [], error: error.localizedDescription))
}

let lines: [String] = (textReq.results ?? []).compactMap { obs in
    obs.topCandidates(1).first?.string.trimmingCharacters(in: .whitespacesAndNewlines)
}.filter { !$0.isEmpty }

let tags: [TagEntry] = (classReq.results ?? [])
    .filter { $0.confidence >= 0.20 }
    .sorted { $0.confidence > $1.confidence }
    .prefix(12)
    .map { TagEntry(label: $0.identifier, confidence: Double(($0.confidence * 1000).rounded()) / 1000.0) }

let ms = Double(DispatchTime.now().uptimeNanoseconds - t0) / 1_000_000.0
emit(VisionResult(
    ok: true,
    engine: "apple-vision-ane",
    imagePath: path,
    wallMs: (ms * 10).rounded() / 10,
    text: lines.joined(separator: " "),
    lines: lines,
    tags: tags,
    error: nil
))
