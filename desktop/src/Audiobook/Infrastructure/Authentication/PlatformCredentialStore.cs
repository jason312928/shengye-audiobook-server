using System.ComponentModel;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using Audiobook.Application.Abstractions;
using Audiobook.Application.Localization;

namespace Audiobook.Infrastructure.Authentication;

public sealed class PlatformCredentialStore : ICredentialStore
{
    private const string ServiceName = "Audiobook.Desktop";

    public Task<string?> GetTokenAsync(string credentialId, CancellationToken cancellationToken)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(credentialId);
        cancellationToken.ThrowIfCancellationRequested();

        if (OperatingSystem.IsWindows())
        {
            return Task.FromResult(WindowsCredentials.Read(credentialId));
        }

        return OperatingSystem.IsMacOS()
            ? RunReadAsync("security", ["find-generic-password", "-a", credentialId, "-s", ServiceName, "-w"], cancellationToken)
            : RunReadAsync("secret-tool", ["lookup", "service", ServiceName, "account", credentialId], cancellationToken);
    }

    public Task SetTokenAsync(string credentialId, string token, CancellationToken cancellationToken)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(credentialId);
        ArgumentException.ThrowIfNullOrWhiteSpace(token);
        cancellationToken.ThrowIfCancellationRequested();

        if (OperatingSystem.IsWindows())
        {
            WindowsCredentials.Write(credentialId, token);
            return Task.CompletedTask;
        }

        return OperatingSystem.IsMacOS()
            ? RunWriteAsync(
                "security",
                ["add-generic-password", "-U", "-a", credentialId, "-s", ServiceName, "-w", token],
                null,
                cancellationToken)
            : RunWriteAsync(
                "secret-tool",
                ["store", "--label=Audiobook Desktop", "service", ServiceName, "account", credentialId],
                token,
                cancellationToken);
    }

    public Task DeleteTokenAsync(string credentialId, CancellationToken cancellationToken)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(credentialId);
        cancellationToken.ThrowIfCancellationRequested();

        if (OperatingSystem.IsWindows())
        {
            WindowsCredentials.Delete(credentialId);
            return Task.CompletedTask;
        }

        return OperatingSystem.IsMacOS()
            ? RunWriteAsync("security", ["delete-generic-password", "-a", credentialId, "-s", ServiceName], null, cancellationToken, true)
            : RunWriteAsync("secret-tool", ["clear", "service", ServiceName, "account", credentialId], null, cancellationToken, true);
    }

    private static async Task<string?> RunReadAsync(
        string fileName,
        IReadOnlyList<string> arguments,
        CancellationToken cancellationToken)
    {
        var result = await RunProcessAsync(fileName, arguments, null, cancellationToken).ConfigureAwait(false);
        return result.ExitCode == 0 ? result.StandardOutput.TrimEnd('\r', '\n') : null;
    }

    private static async Task RunWriteAsync(
        string fileName,
        IReadOnlyList<string> arguments,
        string? standardInput,
        CancellationToken cancellationToken,
        bool ignoreNotFound = false)
    {
        var result = await RunProcessAsync(fileName, arguments, standardInput, cancellationToken).ConfigureAwait(false);
        if (result.ExitCode != 0 && !ignoreNotFound)
        {
            throw new CredentialStoreUnavailableException(UiText.CredentialOperationRejected);
        }
    }

    private static async Task<ProcessResult> RunProcessAsync(
        string fileName,
        IReadOnlyList<string> arguments,
        string? standardInput,
        CancellationToken cancellationToken)
    {
        try
        {
            var startInfo = new ProcessStartInfo(fileName)
            {
                RedirectStandardInput = standardInput is not null,
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                UseShellExecute = false,
                CreateNoWindow = true,
            };
            foreach (var argument in arguments)
            {
                startInfo.ArgumentList.Add(argument);
            }

            using var process = Process.Start(startInfo)
                ?? throw new CredentialStoreUnavailableException(UiText.CredentialProcessStartFailed);
            if (standardInput is not null)
            {
                await process.StandardInput.WriteAsync(standardInput.AsMemory(), cancellationToken).ConfigureAwait(false);
                process.StandardInput.Close();
            }

            var outputTask = process.StandardOutput.ReadToEndAsync(cancellationToken);
            var errorTask = process.StandardError.ReadToEndAsync(cancellationToken);
            await process.WaitForExitAsync(cancellationToken).ConfigureAwait(false);
            return new ProcessResult(process.ExitCode, await outputTask.ConfigureAwait(false), await errorTask.ConfigureAwait(false));
        }
        catch (Win32Exception exception)
        {
            throw new CredentialStoreUnavailableException(
                UiText.CredentialStoreUnavailable,
                exception);
        }
    }

    private sealed record ProcessResult(int ExitCode, string StandardOutput, string StandardError);

    private static class WindowsCredentials
    {
        private const int CredTypeGeneric = 1;
        private const int CredPersistLocalMachine = 2;
        private const int ErrorNotFound = 1168;

        public static string? Read(string target)
        {
            if (!CredRead(target, CredTypeGeneric, 0, out var credentialPointer))
            {
                var error = Marshal.GetLastWin32Error();
                if (error == ErrorNotFound)
                {
                    return null;
                }

                throw new CredentialStoreUnavailableException(
                    UiText.WindowsCredentialReadFailed,
                    new Win32Exception(error));
            }

            try
            {
                var credential = Marshal.PtrToStructure<Credential>(credentialPointer);
                if (credential.CredentialBlob == IntPtr.Zero || credential.CredentialBlobSize == 0)
                {
                    return null;
                }

                var bytes = new byte[credential.CredentialBlobSize];
                Marshal.Copy(credential.CredentialBlob, bytes, 0, bytes.Length);
                return Encoding.UTF8.GetString(bytes);
            }
            finally
            {
                CredFree(credentialPointer);
            }
        }

        public static void Write(string target, string token)
        {
            var bytes = Encoding.UTF8.GetBytes(token);
            var blob = Marshal.AllocCoTaskMem(bytes.Length);
            try
            {
                Marshal.Copy(bytes, 0, blob, bytes.Length);
                var credential = new Credential
                {
                    Type = CredTypeGeneric,
                    TargetName = target,
                    CredentialBlobSize = (uint)bytes.Length,
                    CredentialBlob = blob,
                    Persist = CredPersistLocalMachine,
                    UserName = Environment.UserName,
                };

                if (!CredWrite(ref credential, 0))
                {
                    var error = Marshal.GetLastWin32Error();
                    throw new CredentialStoreUnavailableException(
                        UiText.WindowsCredentialWriteFailed,
                        new Win32Exception(error));
                }
            }
            finally
            {
                Marshal.FreeCoTaskMem(blob);
                CryptographicOperations.ZeroMemory(bytes);
            }
        }

        public static void Delete(string target)
        {
            if (!CredDelete(target, CredTypeGeneric, 0))
            {
                var error = Marshal.GetLastWin32Error();
                if (error != ErrorNotFound)
                {
                    throw new CredentialStoreUnavailableException(
                        UiText.WindowsCredentialDeleteFailed,
                        new Win32Exception(error));
                }
            }
        }

        [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
        private struct Credential
        {
            public uint Flags;
            public uint Type;
            public string TargetName;
            public string? Comment;
            public System.Runtime.InteropServices.ComTypes.FILETIME LastWritten;
            public uint CredentialBlobSize;
            public IntPtr CredentialBlob;
            public uint Persist;
            public uint AttributeCount;
            public IntPtr Attributes;
            public string? TargetAlias;
            public string UserName;
        }

        [DllImport("advapi32.dll", EntryPoint = "CredReadW", CharSet = CharSet.Unicode, SetLastError = true)]
        [return: MarshalAs(UnmanagedType.Bool)]
        private static extern bool CredRead(string target, int type, int flags, out IntPtr credential);

        [DllImport("advapi32.dll", EntryPoint = "CredWriteW", CharSet = CharSet.Unicode, SetLastError = true)]
        [return: MarshalAs(UnmanagedType.Bool)]
        private static extern bool CredWrite([In] ref Credential credential, uint flags);

        [DllImport("advapi32.dll", EntryPoint = "CredDeleteW", CharSet = CharSet.Unicode, SetLastError = true)]
        [return: MarshalAs(UnmanagedType.Bool)]
        private static extern bool CredDelete(string target, int type, int flags);

        [DllImport("advapi32.dll")]
        private static extern void CredFree(IntPtr credential);
    }
}
