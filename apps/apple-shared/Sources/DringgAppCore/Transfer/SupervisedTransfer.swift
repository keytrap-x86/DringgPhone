import DringgKit
import Foundation

public enum TransferMode: String, CaseIterable, Sendable { case blind, supervised }

public struct SupervisedTransfer: Equatable, Sendable, Identifiable {
    public enum Phase: Sendable { case dialing, ready, transferring, failed }
    public let id: UUID
    public let sourceID: CallID
    public internal(set) var consultationID: CallID?
    public let destination: String
    public internal(set) var phase: Phase
    public internal(set) var isBusy: Bool
    public var canComplete: Bool { phase == .ready && !isBusy }
    public var canCancel: Bool { phase != .transferring && !isBusy }

    init(source: CallID, destination: String) {
        id = UUID()
        sourceID = source
        consultationID = nil
        self.destination = destination
        phase = .dialing
        isBusy = true
    }
}
